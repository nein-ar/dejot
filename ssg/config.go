// Package ssg turns Djot sources, data files and theme templates into a static
// site. It deliberately owns no vocabulary about any particular kind of site:
// pages, sections, data, templates and outputs are the only concepts it knows.
package ssg

import (
	"fmt"
	htmltmpl "html/template"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Config is the site configuration. Everything that is not a core path or
// identity setting belongs in Params; templates read it through .Site.Params.
type Config struct {
	Title         string   `toml:"title"`
	Description   string   `toml:"description"`
	BaseURL       string   `toml:"base_url"`
	LanguageCode  string   `toml:"language_code"`
	Theme         string   `toml:"theme"`
	ThemesDir     string   `toml:"themes_dir"`
	LayoutsDir    string   `toml:"layouts_dir"`
	ContentDir    string   `toml:"content_dir"`
	DataDir       string   `toml:"data_dir"`
	StaticDir     string   `toml:"static_dir"`
	StaticDirs    []string `toml:"static_dirs"`
	ArchetypesDir string   `toml:"archetypes_dir"`
	OutputDir     string   `toml:"output_dir"`
	CacheDir      string   `toml:"cache_dir"`
	UglyURLs      bool     `toml:"ugly_urls"`
	Extensions    []string `toml:"extensions"`
	IndexFile     string   `toml:"index_file"`

	AllowCommands         bool     `toml:"allow_commands"`
	CommandTimeoutSeconds int      `toml:"command_timeout_seconds"`
	CommandDeps           []string `toml:"command_deps"`

	// Taxonomies name the front matter lists that get term pages, such as tags
	Taxonomies []string `toml:"taxonomies"`
	// Paginate splits lists longer than this, 0 never
	Paginate int `toml:"paginate"`
	// FootnoteReturn is the text of the link back from a footnote
	FootnoteReturn string `toml:"footnote_return"`
	// GitInfo dates pages from the last commit that touched them
	GitInfo bool `toml:"git_info"`
	// IgnoreFiles are expressions of content paths that are not read
	IgnoreFiles []string `toml:"ignore_files"`
	BuildDrafts bool     `toml:"build_drafts"`
	BuildFuture bool     `toml:"build_future"`

	// Symbol gives what :name: stands for, such as an emoji. A program sets it,
	// so that only one that wants them carries the table.
	Symbol func(name string) (string, bool) `toml:"-" json:"-"`
	// Funcs are template functions the program adds to the built in ones
	Funcs htmltmpl.FuncMap `toml:"-" json:"-"`
	// Themes are the ones the program carries, by name
	Themes map[string]fs.FS `toml:"-" json:"-"`

	// RootDir is the directory commands run in and the base for relative
	// file/dir/git dependencies. It is derived, not configured.
	RootDir string `toml:"-"`

	Params map[string]any `toml:"params"`
	Menus  map[string]any `toml:"menus"`

	// Extra holds top level keys that are not core settings. They are merged
	// into Params so a site can put shared values at the top level if it wants.
	Extra map[string]any `toml:"-"`
}

var configKeys = map[string]bool{
	"title": true, "description": true, "base_url": true, "language_code": true,
	"theme": true, "themes_dir": true, "layouts_dir": true, "content_dir": true,
	"data_dir": true, "static_dir": true, "static_dirs": true, "archetypes_dir": true, "output_dir": true, "cache_dir": true,
	"ugly_urls": true, "extensions": true, "index_file": true, "params": true,
	"menus": true, "allow_commands": true, "command_timeout_seconds": true,
	"command_deps": true, "taxonomies": true, "paginate": true,
	"footnote_return": true, "git_info": true,
	"ignore_files": true, "build_drafts": true, "build_future": true,
}

// DefaultConfig returns a usable configuration. Paths are relative to the
// current directory, which is also the directory containing the config file
// once LoadConfig has resolved it.
func DefaultConfig() *Config {
	return &Config{
		Title:                 "Site",
		LanguageCode:          "en",
		Theme:                 defaultTheme,
		ThemesDir:             "themes",
		LayoutsDir:            "layouts",
		ContentDir:            "content",
		DataDir:               "data",
		StaticDir:             "static",
		ArchetypesDir:         archetypesName,
		OutputDir:             "public",
		CacheDir:              ".cache",
		Extensions:            []string{".djot"},
		IndexFile:             "_index",
		CommandTimeoutSeconds: 60,
		Params:                make(map[string]any),
		Menus:                 make(map[string]any),
		Extra:                 make(map[string]any),
	}
}

// LoadConfig reads a TOML file. Relative paths in the file are resolved
// relative to the file's directory, not the process working directory.
func LoadConfig(path string) (*Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	if err := toml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}

	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}

	if cfg.Params == nil {
		cfg.Params = make(map[string]any)
	}
	if cfg.Menus == nil {
		cfg.Menus = make(map[string]any)
	}
	if cfg.Extra == nil {
		cfg.Extra = make(map[string]any)
	}
	for k, v := range raw {
		if !configKeys[k] {
			cfg.Extra[k] = v
		}
	}

	base, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	cfg.RootDir = base
	cfg.resolvePaths(base)
	cfg.normalize()
	return cfg, nil
}

// NewConfig builds a configuration for programmatic use. The working
// directory is the base for every relative path.
func NewConfig() *Config {
	cfg := DefaultConfig()
	if cwd, err := os.Getwd(); err == nil {
		cfg.RootDir = cwd
	}
	cfg.normalize()
	return cfg
}

func (c *Config) resolvePaths(base string) {
	resolve := func(p string) string {
		if p == "" || filepath.IsAbs(p) || isRemote(p) {
			return p
		}
		return filepath.Join(base, p)
	}
	c.ThemesDir = resolve(c.ThemesDir)
	c.LayoutsDir = resolve(c.LayoutsDir)
	c.ContentDir = resolve(c.ContentDir)
	c.DataDir = resolve(c.DataDir)
	c.StaticDir = resolve(c.StaticDir)
	c.ArchetypesDir = resolve(c.ArchetypesDir)
	for i, p := range c.StaticDirs {
		c.StaticDirs[i] = resolve(p)
	}
	c.OutputDir = resolve(c.OutputDir)
	c.CacheDir = resolve(c.CacheDir)
}

func (c *Config) normalize() {
	if c.Params == nil {
		c.Params = make(map[string]any)
	}
	if c.Menus == nil {
		c.Menus = make(map[string]any)
	}
	for k, v := range c.Extra {
		if _, exists := c.Params[k]; !exists {
			c.Params[k] = v
		}
	}
	if c.LanguageCode == "" {
		c.LanguageCode = "en"
	}
	if c.Theme == "" {
		c.Theme = defaultTheme
	}
	if c.IndexFile == "" {
		c.IndexFile = "_index"
	}
	if len(c.Extensions) == 0 {
		c.Extensions = []string{".djot"}
	}
	for i, ext := range c.Extensions {
		if ext != "" && ext[0] != '.' {
			c.Extensions[i] = "." + ext
		}
	}
	if c.BaseURL != "" && !strings.HasSuffix(c.BaseURL, "/") {
		c.BaseURL += "/"
	}
}

// Param returns a configuration parameter.
func (c *Config) Param(key string) any {
	if v, ok := c.Params[key]; ok {
		return v
	}
	return nil
}

func isRemote(p string) bool {
	return strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") || strings.HasPrefix(p, "ftp://")
}
