package ssg

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	htmltmpl "html/template"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	texttmpl "text/template"
)

// RenderContext is the value handed to every template.
type RenderContext struct {
	Site    *Site
	Page    *Page
	Pages   []*Page
	Data    map[string]any
	Params  map[string]any
	Menus   map[string][]MenuEntry
	Content htmltmpl.HTML
	Body    htmltmpl.HTML
	// Paginator holds the part of a list that this output shows
	Paginator *Paginator

	Title       string
	Description string
}

func (s *Site) context(p *Page) *RenderContext {
	ctx := &RenderContext{Site: s, Data: s.Data, Menus: s.Menus}
	if p == nil {
		return ctx
	}
	ctx.Page = p
	ctx.Content = htmltmpl.HTML(p.Content)
	ctx.Pages = p.Pages
	ctx.Params = p.Params
	ctx.Title = p.Title
	ctx.Description = stringValue(p.Params["description"])
	ctx.Paginator = &Paginator{Pages: p.RegularPages(), Number: 1, Total: 1}
	return ctx
}

// sharedDirs hold the templates every layout can call. All others are
// layouts, each parsed apart so that one may define the blocks of the base.
var sharedDirs = []string{"partials/", "_partials/", "_markup/", "_default/_markup/"}

func isShared(name string) bool {
	for _, dir := range sharedDirs {
		if strings.HasPrefix(name, dir) {
			return true
		}
	}
	return false
}

// templates are those of one build. Names are paths in the layouts
// directories, with and without their extension.
type templates struct {
	shared  *htmltmpl.Template // never executed, so that it can still be cloned
	run     *htmltmpl.Template // executes partials and hooks
	sources map[string]string  // every template by name
	text    *texttmpl.Template // outputs that are not html

	mu      sync.Mutex
	layouts map[string]*htmltmpl.Template
	stack   []string
}

var templateRefPattern = regexp.MustCompile(`{{-?\s*(?:template|partial)\s+"([^"]+)"`)

func isTemplateFile(name string) bool {
	switch path.Ext(name) {
	case ".html", ".htm", ".tmpl", ".gotmpl", ".xml", ".txt":
		return true
	}
	return false
}

// isText reports whether an output is not html, where html escaping would
// break it
func isText(name string) bool {
	ext := path.Ext(name)
	return ext == ".xml" || ext == ".txt"
}

func (s *Site) loadTemplates() (*templates, error) {
	ts := &templates{
		sources: make(map[string]string),
		layouts: make(map[string]*htmltmpl.Template),
	}
	layers, err := s.Config.layoutLayers()
	if err != nil {
		return nil, err
	}

	// later layers replace earlier files of the same name
	files := make(map[string]string)
	for _, layer := range layers {
		err := walkFiles(layer, func(name string) error {
			if !isTemplateFile(name) {
				return nil
			}
			data, err := fs.ReadFile(layer, name)
			if err != nil {
				return err
			}
			files[name] = string(data)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	funcs := s.funcMap()
	maps.Copy(funcs, s.Config.Funcs)
	ts.shared = htmltmpl.New("__root__").Funcs(funcs).Option("missingkey=zero")
	ts.text = texttmpl.New("__root__").Funcs(texttmpl.FuncMap(funcs)).Option("missingkey=zero")
	for _, name := range names {
		src := files[name]
		aliases := []string{name}
		if ext := path.Ext(name); ext != "" && !isText(name) {
			aliases = append(aliases, strings.TrimSuffix(name, ext))
		}
		for _, alias := range aliases {
			ts.sources[alias] = src
			var err error
			switch {
			case isText(name):
				_, err = ts.text.New(alias).Parse(src)
			case isShared(name):
				_, err = ts.shared.New(alias).Parse(src)
			}
			if err != nil {
				return nil, fmt.Errorf("template %s: %w", name, err)
			}
		}
	}
	if ts.run, err = ts.shared.Clone(); err != nil {
		return nil, err
	}
	return ts, nil
}

func (ts *templates) has(name string) bool {
	_, ok := ts.sources[name]
	return ok
}

// lookup finds a template by its common names. Explicit path wins over a bare
// file name so themes can keep same-named partials in different folders.
func (ts *templates) lookup(name string) string {
	if name == "" {
		return ""
	}
	candidates := []string{name}
	if path.Ext(name) == "" {
		candidates = append(candidates, name+".html")
	}
	for _, dir := range []string{"partials/", "_partials/"} {
		if !strings.HasPrefix(name, dir) {
			candidates = append(candidates, dir+name, dir+name+".html")
		}
	}
	for _, c := range candidates {
		if ts.has(c) {
			return c
		}
	}
	return ""
}

// set returns the shared templates with a base and then a layout parsed on
// top, so that the definitions of the layout replace the blocks of the base
func (ts *templates) set(layout, base string) (*htmltmpl.Template, error) {
	key := layout + "\x00" + base
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if t, ok := ts.layouts[key]; ok {
		return t, nil
	}
	t, err := ts.shared.Clone()
	if err != nil {
		return nil, err
	}
	for _, name := range []string{base, layout} {
		if name == "" || isShared(name) {
			continue
		}
		if _, err := t.New(name).Parse(ts.sources[name]); err != nil {
			return nil, fmt.Errorf("template %s: %w", name, err)
		}
	}
	ts.layouts[key] = t
	return t, nil
}

func (ts *templates) push(name string) {
	ts.mu.Lock()
	ts.stack = append(ts.stack, name)
	ts.mu.Unlock()
}

func (ts *templates) pop() {
	ts.mu.Lock()
	ts.stack = ts.stack[:len(ts.stack)-1]
	ts.mu.Unlock()
}

func (ts *templates) executeIn(t *htmltmpl.Template, name string, ctx any) ([]byte, error) {
	var buf bytes.Buffer
	ts.push(name)
	defer ts.pop()
	if err := t.ExecuteTemplate(&buf, name, ctx); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// execute runs a shared template, a text output or a lone layout
func (ts *templates) execute(name string, ctx any) ([]byte, error) {
	if isText(name) {
		var buf bytes.Buffer
		ts.push(name)
		defer ts.pop()
		if err := ts.text.ExecuteTemplate(&buf, name, ctx); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	if isShared(name) {
		return ts.executeIn(ts.run, name, ctx)
	}
	t, err := ts.set(name, "")
	if err != nil {
		return nil, err
	}
	return ts.executeIn(t, name, ctx)
}

// currentClosureHash covers the running template and all it calls, so that a
// cached command is run again when the template using it changes
func (ts *templates) currentClosureHash() string {
	ts.mu.Lock()
	current := ""
	if len(ts.stack) > 0 {
		current = ts.stack[len(ts.stack)-1]
	}
	ts.mu.Unlock()

	visited := make(map[string]bool)
	var walk func(string)
	walk = func(n string) {
		if n == "" || visited[n] {
			return
		}
		visited[n] = true
		for _, m := range templateRefPattern.FindAllStringSubmatch(ts.sources[n], -1) {
			resolved := ts.lookup(m[1])
			if resolved == "" {
				resolved = m[1]
			}
			walk(resolved)
		}
	}
	if current != "" {
		walk(current)
	} else {
		for n := range ts.sources {
			walk(n)
		}
	}

	names := make([]string, 0, len(visited))
	for n := range visited {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%s:%s\x00", n, hashBytes([]byte(ts.sources[n])))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Site) layoutFor(p *Page, ts *templates) (layout, base string) {
	var candidates []string
	if p.Layout != "" {
		candidates = append(candidates, p.Layout, "_default/"+p.Layout)
	}
	section := ""
	if p.Section != nil {
		section = p.Section.Base()
	} else if p.Kind == KindSection {
		section = p.Base()
	}
	if section != "" {
		candidates = append(candidates, section+"/"+p.Kind)
		if p.isContainer() {
			candidates = append(candidates, section+"/list")
		} else {
			candidates = append(candidates, section+"/single")
		}
	}
	if t := stringValue(p.Params["type"]); t != "" {
		candidates = append(candidates, t, "_default/"+t)
	}
	switch p.Kind {
	case KindHome:
		candidates = append(candidates, "home", "index", "_default/home", "_default/index", "_default/list")
	case KindSection:
		candidates = append(candidates, "list", "section", "_default/list", "_default/section")
	case KindTaxonomy:
		candidates = append(candidates, "terms", "_default/terms", "_default/list")
	case KindTerm:
		candidates = append(candidates, "term", "_default/term", "_default/list")
	default:
		candidates = append(candidates, "single", "page", "_default/single", "_default/page")
	}
	for _, c := range candidates {
		if ts.has(c) && !isShared(c) {
			layout = c
			break
		}
	}
	return layout, ts.base()
}

func (ts *templates) base() string {
	for _, b := range []string{"_default/baseof", "baseof", "_default/base", "base", "_base"} {
		if ts.has(b) {
			return b
		}
	}
	return ""
}

// render runs a layout inside the base. The base gets what the layout wrote as
// .Body, and takes the blocks the layout defined.
func (ts *templates) render(layout, base string, ctx *RenderContext) ([]byte, error) {
	if base == layout {
		base = ""
	}
	t, err := ts.set(layout, base)
	if err != nil {
		return nil, err
	}
	out, err := ts.executeIn(t, layout, ctx)
	if err != nil || base == "" {
		return out, err
	}
	ctx.Body = htmltmpl.HTML(out)
	return ts.executeIn(t, base, ctx)
}

func (s *Site) renderPage(p *Page, ctx *RenderContext, ts *templates) ([]byte, error) {
	layout, base := s.layoutFor(p, ts)
	if layout == "" {
		return nil, fmt.Errorf("no template for %s (kind %s, layout %q)", p.Path, p.Kind, p.Layout)
	}
	if boolValue(p.Params["no_base"]) {
		base = ""
	}
	return ts.render(layout, base, ctx)
}

func (s *Site) partial(name string, ctx any) (htmltmpl.HTML, error) {
	ts, err := s.templates()
	if err != nil {
		return "", err
	}
	resolved := ts.lookup(name)
	if resolved == "" {
		return "", fmt.Errorf("partial %q not found", name)
	}
	out, err := ts.execute(resolved, ctx)
	if err != nil {
		return "", err
	}
	return htmltmpl.HTML(out), nil
}

// templates are loaded once per build. The indirection keeps partial callable
// from inside templates, where there is no build object to close over.
func (s *Site) templates() (*templates, error) {
	if s.ts != nil {
		return s.ts, nil
	}
	ts, err := s.loadTemplates()
	if err != nil {
		return nil, err
	}
	s.ts = ts
	return ts, nil
}
