package ssg

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
)

// Theme layers hold layouts, static files and archetypes. A theme comes from
// the themes directory or is carried by the program in Config.Themes, and may
// extend another one, whose files it overrides by name.

const (
	layoutsName    = "layouts"
	staticName     = "static"
	archetypesName = "archetypes"
	manifestName   = "theme.toml"
	defaultTheme   = "default"
)

type themeManifest struct {
	Extends string `toml:"extends"`
}

type themeLayer struct {
	files fs.FS
	dir   string // where it is on disk, "" for a carried one
}

func (c *Config) theme(name string) (themeLayer, error) {
	if c.ThemesDir != "" {
		dir := filepath.Join(c.ThemesDir, name)
		if stat, err := os.Stat(dir); err == nil && stat.IsDir() {
			return themeLayer{os.DirFS(dir), dir}, nil
		}
	}
	if t, ok := c.Themes[name]; ok {
		return themeLayer{files: t}, nil
	}
	return themeLayer{}, fmt.Errorf("theme %q is neither in %q nor built in", name, c.ThemesDir)
}

// themeChain returns the selected theme and its ancestors, the root first
func (c *Config) themeChain() ([]themeLayer, error) {
	var layers []themeLayer
	seen := make(map[string]bool)
	name := c.Theme
	for name != "" {
		if seen[name] {
			return nil, fmt.Errorf("theme %q extends itself", name)
		}
		seen[name] = true
		layer, err := c.theme(name)
		if err != nil {
			// a site without themes keeps the default name and no theme
			if name == defaultTheme && len(layers) == 0 {
				return nil, nil
			}
			return nil, err
		}
		layers = append([]themeLayer{layer}, layers...)
		data, err := fs.ReadFile(layer.files, manifestName)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return nil, err
		}
		var m themeManifest
		if err := toml.Unmarshal(data, &m); err != nil {
			return nil, fmt.Errorf("theme %q: %w", name, err)
		}
		name = m.Extends
	}
	return layers, nil
}

// ThemeDir returns the directory of the selected theme, or "" when it is not
// one on disk
func (c *Config) ThemeDir() string {
	if c.Theme == "" || c.ThemesDir == "" {
		return ""
	}
	p := filepath.Join(c.ThemesDir, c.Theme)
	if stat, err := os.Stat(p); err == nil && stat.IsDir() {
		return p
	}
	return ""
}

// ThemeChain returns the theme directories on disk, from the root ancestor to
// the selected theme. Themes a program carries have no directory.
func (c *Config) ThemeChain() []string {
	layers, err := c.themeChain()
	if err != nil {
		return nil
	}
	var dirs []string
	for _, l := range layers {
		if l.dir != "" {
			dirs = append(dirs, l.dir)
		}
	}
	return dirs
}

// StaticLayers are the static files of the themes and the site, the most
// general first, so that a later one wins
func (c *Config) StaticLayers() ([]fs.FS, error) {
	return c.layers(staticName, append([]string{c.StaticDir}, c.StaticDirs...)...)
}

// layers returns every directory of one name, from the most general to the
// most specific: themes first, then the site
func (c *Config) layers(name string, own ...string) ([]fs.FS, error) {
	themes, err := c.themeChain()
	if err != nil {
		return nil, err
	}
	var out []fs.FS
	add := func(base fs.FS, dir string) error {
		if _, err := fs.Stat(base, dir); os.IsNotExist(err) {
			return nil
		} else if err != nil {
			return err
		}
		sub, err := fs.Sub(base, dir)
		if err != nil {
			return err
		}
		out = append(out, sub)
		return nil
	}
	for _, t := range themes {
		if err := add(t.files, name); err != nil {
			return nil, err
		}
	}
	for _, dir := range own {
		if dir == "" {
			continue
		}
		if stat, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return nil, err
		} else if stat.IsDir() {
			out = append(out, os.DirFS(dir))
		}
	}
	return out, nil
}

func (c *Config) layoutLayers() ([]fs.FS, error) {
	return c.layers(layoutsName, c.LayoutsDir)
}

// walkFiles calls fn for every file below a layer, hidden ones left out, in
// lexical order
func walkFiles(layer fs.FS, fn func(name string) error) error {
	return fs.WalkDir(layer, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != "." && isHidden(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		return fn(p)
	})
}

func isHidden(name string) bool {
	return len(name) > 1 && name[0] == '.'
}
