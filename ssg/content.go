package ssg

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nein-ar/dejot/aspec"
	"github.com/nein-ar/dejot/params"
	"github.com/nein-ar/dejot/render/html"
)

var headingRE = regexp.MustCompile(`(?m)^#{1,6}[ \t]+(.+?)[ \t]*#*[ \t]*$`)

// New creates an empty site. Nothing is read from disk until Load is called.
func New(cfg *Config) *Site {
	if cfg == nil {
		cfg = NewConfig()
	}
	return &Site{
		Config:    cfg,
		Data:      make(map[string]any),
		Menus:     menus(cfg.Menus),
		execCache: newCommandCache(filepath.Join(cfg.CacheDir, "exec")),
		depHashes: make(map[string]string),
	}
}

// AddData exposes a value to templates as .Site.Data.<name>. Programmatic data
// is merged with data loaded from disk; the programmatic value wins.
func (s *Site) AddData(name string, value any) *Site {
	s.Data[name] = value
	return s
}

// AddPage adds a page that did not come from the content directory. The page's
// Path and URL are normalised the same way disk pages are.
func (s *Site) AddPage(p *Page) *Site {
	if p == nil {
		return s
	}
	if p.Params == nil {
		p.Params = make(map[string]any)
	}
	if p.Kind == "" {
		p.Kind = "page"
	}
	p.site = s
	if p.Path == "" {
		p.Path = pagePathFromRel(p.RelPath, p.Params, s.Config)
	}
	if p.URL == "" {
		p.URL = urlFromPath(p.Path)
	}
	if p.RelURL == "" {
		p.RelURL = s.relURL(p.URL)
	}
	s.Pages = append(s.Pages, p)
	return s
}

// NewPage is a convenience constructor for programmatic pages.
func (s *Site) NewPage(title, relPath, layout string, p Params) *Page {
	pge := newPage()
	pge.Title = title
	pge.RelPath = relPath
	pge.Layout = layout
	pge.Kind = "page"
	for k, v := range p {
		pge.Params[k] = v
	}
	return pge
}

// Params is the small map used by programmatic page helpers.
type Params map[string]any

// Load reads content and data from the configured directories. Missing
// directories are not an error; a site may be assembled entirely in code.
func (s *Site) Load() error {
	if err := s.loadContent(); err != nil {
		return err
	}
	if err := s.loadData(); err != nil {
		return err
	}
	return nil
}

func (s *Site) loadContent() error {
	dir := s.Config.ContentDir
	if dir == "" {
		return nil
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil
	}

	ignore := make([]*regexp.Regexp, len(s.Config.IgnoreFiles))
	for i, expr := range s.Config.IgnoreFiles {
		re, err := regexp.Compile(expr)
		if err != nil {
			return fmt.Errorf("ignore_files %q: %w", expr, err)
		}
		ignore[i] = re
	}

	var pages []*Page
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			name := info.Name()
			if p != dir && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(info.Name(), ".") || !s.hasExtension(info.Name()) {
			return nil
		}

		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		for _, re := range ignore {
			if re.MatchString(rel) {
				return nil
			}
		}
		pge, err := s.loadPage(p, rel)
		if err != nil {
			return err
		}
		if (pge.Draft && !s.Config.BuildDrafts) || (pge.Date.After(time.Now()) && !s.Config.BuildFuture) {
			return nil
		}
		pages = append(pages, pge)
		return nil
	})
	if err != nil {
		return err
	}

	if s.Config.GitInfo {
		if err := dateFromGit(dir, pages); err != nil {
			return err
		}
	}
	s.Pages = s.buildTree(append(s.Pages, pages...))
	return nil
}

func (s *Site) hasExtension(name string) bool {
	for _, ext := range s.Config.Extensions {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

func (s *Site) loadPage(filename, rel string) (*Page, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	fm, body, err := parseFrontMatter(data, filename)
	if err != nil {
		return nil, err
	}
	title, layout, slug, kind, weight, draft, date, updated, pageParams := normalizeFrontMatter(fm)

	ext := filepath.Ext(rel)
	relNoExt := strings.TrimSuffix(rel, ext)
	base := path.Base(relNoExt)
	dir := path.Dir(relNoExt)
	if dir == "." {
		dir = ""
	}

	isIndex := base == s.Config.IndexFile
	if kind == "" {
		if isIndex {
			if dir == "" {
				kind = "home"
			} else {
				kind = "section"
			}
		} else {
			kind = "page"
		}
	}

	relPath := ""
	if isIndex {
		relPath = dir
	} else {
		name := base
		if slug != "" {
			name = slug
		}
		relPath = path.Join(dir, name)
	}

	p := newPage()
	p.Source = filename
	p.RelPath = rel
	p.Title = title
	if p.Title == "" {
		p.Title = fallbackTitle(body, base)
		// the name of an index file says nothing of the list
		if isIndex && p.Title == base {
			p.Title = ""
		}
	}
	if kind == "home" {
		p.Title = firstNonEmpty(title, s.Config.Title)
	}
	p.Kind = kind
	p.Layout = layout
	p.Weight = weight
	p.Draft = draft
	p.Date = date
	p.Updated = updated
	p.Params = pageParams
	p.Raw = body
	p.Summary = stringValue(fm["summary"])
	p.site = s

	if rawURL := stringValue(fm["url"]); rawURL != "" {
		p.Path, p.URL, _ = normalizeURL(rawURL, s.Config.UglyURLs)
	} else {
		p.Path = pathFromRel(relPath, s.Config)
		p.URL = urlFromPath(p.Path)
	}
	p.RelURL = s.relURL(p.URL)

	return p, nil
}

func fallbackTitle(body []byte, base string) string {
	if m := headingRE.FindSubmatch(body); len(m) > 1 {
		return strings.TrimSpace(string(m[1]))
	}
	return base
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func pathFromRel(rel string, cfg *Config) string {
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return "index.html"
	}
	if cfg.UglyURLs {
		return rel + ".html"
	}
	return path.Join(rel, "index.html")
}

func pagePathFromRel(rel string, p map[string]any, cfg *Config) string {
	if raw := stringValue(p["url"]); raw != "" {
		out, _, _ := normalizeURL(raw, cfg.UglyURLs)
		return out
	}
	return pathFromRel(rel, cfg)
}

func urlFromPath(p string) string {
	if p == "index.html" {
		return "/"
	}
	if strings.HasSuffix(p, "/index.html") {
		return "/" + strings.TrimSuffix(p, "index.html")
	}
	return "/" + p
}

// relURL puts the path of the base URL in front, for sites not at the root
func (s *Site) relURL(u string) string {
	if u == "" || isRemote(u) || strings.HasPrefix(u, "//") {
		return u
	}
	base, err := url.Parse(s.Config.BaseURL)
	if err != nil {
		return u
	}
	return strings.TrimSuffix(base.Path, "/") + "/" + strings.TrimPrefix(u, "/")
}

// menus orders the configured menu entries by weight
func menus(conf map[string]any) map[string][]MenuEntry {
	out := make(map[string][]MenuEntry, len(conf))
	for name, v := range conf {
		items, _ := v.([]any)
		entries := make([]MenuEntry, 0, len(items))
		for _, item := range items {
			m, _ := item.(map[string]any)
			entries = append(entries, MenuEntry{
				Identifier: stringValue(m["identifier"]),
				Name:       stringValue(m["name"]),
				URL:        stringValue(m["url"]),
				Weight:     intValue(m["weight"]),
			})
		}
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Weight < entries[j].Weight })
		out[name] = entries
	}
	return out
}

// dateFromGit sets the time a page was updated to that of the last commit
// that touched its file
func dateFromGit(dir string, pages []*Page) error {
	out, err := exec.Command("git", "-C", dir, "log", "--relative", "--name-only", "--format=%x00%ct", "--", ".").Output()
	if err != nil {
		return fmt.Errorf("git_info: git log in %s: %w", dir, err)
	}
	when := make(map[string]time.Time)
	for _, commit := range strings.Split(string(out), "\x00") {
		lines := strings.Split(commit, "\n")
		stamp, err := strconv.ParseInt(strings.TrimSpace(lines[0]), 10, 64)
		if err != nil {
			continue
		}
		for _, file := range lines[1:] {
			if _, seen := when[file]; !seen && file != "" {
				when[file] = time.Unix(stamp, 0)
			}
		}
	}
	for _, p := range pages {
		if t, ok := when[p.RelPath]; ok {
			p.Updated = t
			if p.Date.IsZero() {
				p.Date = t
			}
		}
	}
	return nil
}

func renderDjot(body []byte, baseDir string) (string, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return "", nil
	}
	doc, err := aspec.Compile(body, baseDir, aspec.Default())
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := html.NewHTMLRenderer(doc.AST, params.Params{}).Render(&buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// Render converts Djot source to HTML. It is the library entry point for
// callers that do not need a whole site.
func Render(source []byte, baseDir string) (string, error) {
	return renderDjot(source, baseDir)
}

// RenderFile renders a Djot file, honouring aspec includes and variables.
func RenderFile(filename string) (string, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return "", err
	}
	_, body, err := parseFrontMatter(data, filename)
	if err != nil {
		return "", err
	}
	return renderDjot(body, filepath.Dir(filename))
}

// Load is a shorthand for a site that only loads files from disk.
func Load(cfg *Config) (*Site, error) {
	s := New(cfg)
	if err := s.Load(); err != nil {
		return nil, err
	}
	return s, nil
}

// String makes diagnostics readable.
func (p *Page) String() string {
	return fmt.Sprintf("%s (%s)", p.URL, p.Kind)
}
