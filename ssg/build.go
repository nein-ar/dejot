package ssg

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// BuildOptions controls a build.
type BuildOptions struct {
	// Force ignores the cached fingerprint and re-renders every page.
	Force bool
	// DryRun gathers what would change without touching the output directory.
	DryRun bool
}

// BuildResult describes what happened. A skipped build is the common case and
// costs one fingerprint, no Djot parsing and no template execution.
type BuildResult struct {
	Skipped     bool
	Fingerprint string
	Pages       int
	Written     int
	Removed     int
	Duration    time.Duration
}

type outputSpec struct {
	Path     string
	Data     []byte
	Template string
	Context  any
}

// AddOutput queues a raw output file, such as JSON or a generated script.
func (s *Site) AddOutput(p string, data []byte) *Site {
	s.outputs = append(s.outputs, outputSpec{Path: cleanOutputPath(p), Data: data})
	return s
}

// AddTemplateOutput queues an output rendered from a template. This is how
// feeds, machine indexes and other non-page resources stay themeable.
func (s *Site) AddTemplateOutput(p, templateName string, ctx any) *Site {
	s.outputs = append(s.outputs, outputSpec{Path: cleanOutputPath(p), Template: templateName, Context: ctx})
	return s
}

// Build renders the site. Pages already present in memory are included.
func (s *Site) Build() (BuildResult, error) {
	return s.BuildWithOptions(BuildOptions{})
}

// BuildWithOptions is Build with explicit control over cache and dry run.
func (s *Site) BuildWithOptions(opts BuildOptions) (BuildResult, error) {
	start := time.Now()
	result := BuildResult{}

	if s.Config == nil {
		return result, fmt.Errorf("ssg: nil config")
	}
	if s.Config.OutputDir == "" {
		return result, fmt.Errorf("ssg: empty output directory")
	}

	s.resetDependencyHashes()
	s.ts = nil
	s.Pages = s.buildTree(s.Pages)

	m := loadManifest(manifestPath(s.Config))
	fp, err := s.fingerprint()
	if err != nil {
		return result, err
	}
	result.Fingerprint = fp

	if !opts.Force && m.Fingerprint == fp && m.complete(s.Config.OutputDir) {
		result.Skipped = true
		result.Duration = time.Since(start)
		return result, nil
	}

	ts, err := s.templates()
	if err != nil {
		return result, err
	}

	// taxonomy pages come and go with the content, so they are made anew and
	// never kept among the pages of the site
	own := s.Pages
	defer func() { s.Pages = own }()
	if len(s.Config.Taxonomies) > 0 {
		made := s.taxonomyPages(own)
		s.Pages = s.buildTree(append(append([]*Page{}, own...), made...))
		attachTerms(s.Pages)
	}
	sort.SliceStable(s.Pages, func(i, j int) bool { return s.Pages[i].Path < s.Pages[j].Path })

	// Djot work happens only after the cache has failed to prove a no-op, and
	// all of it before any layout, since lists show the pages they list
	for _, p := range s.Pages {
		if p.Load == nil && p.Content == "" {
			if err := s.renderContent(p, ts); err != nil {
				return result, fmt.Errorf("ssg: %s: %w", p.Source, err)
			}
		}
	}

	if opts.DryRun {
		result.Pages = len(s.Pages)
		result.Duration = time.Since(start)
		return result, nil
	}

	if err := os.MkdirAll(s.Config.OutputDir, 0755); err != nil {
		return result, err
	}

	touched := make(map[string]bool)
	next := newManifest()
	next.Fingerprint = fp

	write := func(rel string, data []byte) error {
		rel = cleanOutputPath(rel)
		if rel == "" {
			return fmt.Errorf("ssg: empty output path")
		}
		h := hashBytes(data)
		touched[rel] = true
		next.Entries[rel] = manifestEntry{Hash: h, Size: int64(len(data))}
		if old, ok := m.Entries[rel]; ok && old.Hash == h {
			if _, err := os.Stat(filepath.Join(s.Config.OutputDir, filepath.FromSlash(rel))); err == nil {
				return nil
			}
		}
		full := filepath.Join(s.Config.OutputDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			return err
		}
		tmp := full + ".ssg-tmp"
		if err := os.WriteFile(tmp, data, 0644); err != nil {
			return err
		}
		if err := os.Rename(tmp, full); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		result.Written++
		return nil
	}

	if err := s.copyStatic(write); err != nil {
		return result, err
	}

	emit := func(p *Page) error {
		if p.Load != nil {
			content, err := p.Load()
			if err != nil {
				return fmt.Errorf("ssg: %s: %w", p.Path, err)
			}
			p.Content = content
			defer func() { p.Content = "" }()
		}
		for _, o := range s.paginate(p) {
			ctx := s.context(p)
			ctx.Paginator = o.paginator
			out, err := s.renderPage(p, ctx, ts)
			if err != nil {
				return err
			}
			if err := write(o.path, out); err != nil {
				return err
			}
			result.Pages++
		}
		return nil
	}
	for _, p := range s.Pages {
		if err := emit(p); err != nil {
			return result, err
		}
	}
	if missing := s.notFoundPage(ts); missing != nil {
		if err := emit(missing); err != nil {
			return result, err
		}
	}

	for _, spec := range append(s.siteOutputs(ts), s.outputs...) {
		data := spec.Data
		if spec.Template != "" {
			name := ts.lookup(spec.Template)
			if name == "" {
				return result, fmt.Errorf("ssg: output template %q not found", spec.Template)
			}
			out, err := ts.execute(name, spec.Context)
			if err != nil {
				return result, err
			}
			data = out
		}
		if err := write(spec.Path, data); err != nil {
			return result, err
		}
	}

	// Remove outputs that this build no longer produces. This also makes a
	// theme switch clean: the previous theme's generated files do not linger.
	removedDirs := make(map[string]bool)
	for rel := range m.Entries {
		if touched[rel] {
			continue
		}
		full := filepath.Join(s.Config.OutputDir, filepath.FromSlash(rel))
		if err := os.Remove(full); err == nil {
			result.Removed++
			removedDirs[filepath.Dir(full)] = true
		}
	}
	pruneEmptyDirs(s.Config.OutputDir, removedDirs)

	if err := saveManifest(manifestPath(s.Config), next); err != nil {
		return result, err
	}
	if s.execCache != nil {
		if err := s.execCache.GC(); err != nil {
			return result, err
		}
	}
	result.Duration = time.Since(start)
	return result, nil
}

const notFoundName = "404"

// notFoundPage is the page a host shows for a missing path, made when the
// theme has a layout for it and the content has none
func (s *Site) notFoundPage(ts *templates) *Page {
	at := notFoundName + ".html"
	if !ts.has(notFoundName) {
		return nil
	}
	for _, p := range s.Pages {
		if p.Path == at {
			return nil
		}
	}
	p := newPage()
	p.site, p.Kind, p.Layout, p.Title = s, KindPage, notFoundName, notFoundName
	p.Path, p.URL = at, "/"+at
	p.RelURL = s.relURL(p.URL)
	return p
}

// siteOutputs are the files besides pages that a theme asks for by having a
// template of their name: feeds of every list, a sitemap and robots.txt
func (s *Site) siteOutputs(ts *templates) []outputSpec {
	var out []outputSpec
	if ts.has("rss.xml") {
		for _, p := range s.Pages {
			if p.isContainer() {
				out = append(out, outputSpec{
					Path: path.Join(path.Dir(p.Path), "index.xml"), Template: "rss.xml", Context: s.context(p),
				})
			}
		}
	}
	for _, name := range []string{"sitemap.xml", "robots.txt"} {
		if ts.has(name) {
			out = append(out, outputSpec{Path: name, Template: name, Context: s.context(s.Home)})
		}
	}
	return out
}

func sourceDir(p *Page) string {
	if p.Source != "" {
		return filepath.Dir(p.Source)
	}
	return ""
}

func cleanOutputPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimPrefix(filepath.ToSlash(p), "/")
	p = path.Clean(p)
	if p == "." {
		return ""
	}
	if strings.HasPrefix(p, "../") || p == ".." {
		return ""
	}
	return p
}

func pruneEmptyDirs(root string, dirs map[string]bool) {
	for dir := range dirs {
		for strings.HasPrefix(dir, root) && dir != root {
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) > 0 {
				break
			}
			if err := os.Remove(dir); err != nil {
				break
			}
			dir = filepath.Dir(dir)
		}
	}
}

// a static file under this directory belongs to what its next element names,
// and is written only for a site some page of which uses that
const useDir = "_use/"

// wanted is where a static file goes, and whether it goes anywhere
func (s *Site) wanted(name string) (string, bool) {
	rest, ok := strings.CutPrefix(name, useDir)
	if !ok {
		return name, true
	}
	use, out, ok := strings.Cut(rest, "/")
	if !ok {
		return "", false
	}
	for _, p := range s.Pages {
		if p.Uses(use) {
			return out, true
		}
	}
	return "", false
}

// published is where a static file goes when something uses it
func published(name string) (string, bool) {
	rest, ok := strings.CutPrefix(name, useDir)
	if !ok {
		return name, true
	}
	_, out, ok := strings.Cut(rest, "/")
	return out, ok
}

type staticFile struct {
	layer fs.FS
	name  string
}

func (f staticFile) read() ([]byte, error) { return fs.ReadFile(f.layer, f.name) }

// staticFiles maps every output name to the file that gives it. later layers
// replace earlier files of the same name
func (s *Site) staticFiles(where func(string) (string, bool)) (map[string]staticFile, error) {
	layers, err := s.Config.StaticLayers()
	if err != nil {
		return nil, err
	}
	from := make(map[string]staticFile)
	for _, layer := range layers {
		err := walkFiles(layer, func(name string) error {
			if out, ok := where(name); ok {
				from[out] = staticFile{layer, name}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return from, nil
}

func (s *Site) copyStatic(write func(string, []byte) error) error {
	from, err := s.staticFiles(s.wanted)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(from))
	for name := range from {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data, err := from[name].read()
		if err != nil {
			return err
		}
		if err := write(name, data); err != nil {
			return err
		}
	}
	return nil
}

func (s *Site) fingerprint() (string, error) {
	h := sha256.New()
	add := func(format string, values ...any) {
		fmt.Fprintf(h, format, values...)
		h.Write([]byte{0})
	}

	add("version:%s", manifestVersion)
	for _, value := range []any{s.Config, s.Data, s.Menus} {
		encoded, err := json.Marshal(value)
		if err != nil {
			return "", fmt.Errorf("ssg: fingerprint: %w", err)
		}
		add("%s", encoded)
	}

	layouts, err := s.Config.layoutLayers()
	if err != nil {
		return "", err
	}
	static, err := s.Config.StaticLayers()
	if err != nil {
		return "", err
	}
	for _, layer := range append(layouts, static...) {
		if err := hashLayer(h, layer); err != nil {
			return "", err
		}
	}
	for _, dir := range []string{s.Config.ContentDir, s.Config.DataDir} {
		if _, err := os.Stat(dir); err == nil {
			if err := hashLayer(h, os.DirFS(dir)); err != nil {
				return "", err
			}
		}
	}

	deps, err := s.templateCommandDeps()
	if err != nil {
		return "", err
	}
	deps = append(deps, s.Config.CommandDeps...)
	sort.Strings(deps)
	for _, spec := range uniq(deps).([]string) {
		add("cmd-dep:%s:%s", spec, s.hashDependency(Dependency{Spec: spec}))
	}

	for _, p := range s.Pages {
		add("page:%s|%s|%s|%s|%d|%d|%t|%s", p.Path, p.Kind, p.Layout, p.Title, p.Weight, p.Date.Unix(), p.Draft, p.Version)
		params, err := json.Marshal(p.Params)
		if err != nil {
			return "", fmt.Errorf("ssg: %s: front matter: %w", p.Path, err)
		}
		add("params:%s", params)
		add("raw:%s", p.Raw)
		if len(p.Raw) == 0 && p.Load == nil {
			add("content:%s", p.Content)
		}
	}
	for _, out := range s.outputs {
		add("out:%s|%s", out.Path, out.Template)
		if out.Template != "" {
			ctx, err := json.Marshal(out.Context)
			if err != nil {
				return "", fmt.Errorf("ssg: output %s: %w", out.Path, err)
			}
			add("ctx:%s", ctx)
		} else {
			add("bytes:%s", out.Data)
		}
	}
	return hexHash(h), nil
}

func hexHash(h hash.Hash) string {
	return fmt.Sprintf("%x", h.Sum(nil))
}

func hashLayer(h hash.Hash, layer fs.FS) error {
	return walkFiles(layer, func(name string) error {
		data, err := fs.ReadFile(layer, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "file:%s:%d:", name, len(data))
		h.Write(data)
		h.Write([]byte{0})
		return nil
	})
}

// ReadOutput is a small convenience for callers that need a rendered file
// without walking the output directory themselves.
func ReadOutput(cfg *Config, rel string) ([]byte, error) {
	return os.ReadFile(filepath.Join(cfg.OutputDir, filepath.FromSlash(cleanOutputPath(rel))))
}

// WriteTree writes a set of in-memory files. It is useful for tests and for
// generators that need to materialise their sources before a build.
func WriteTree(root string, files map[string][]byte) error {
	for rel, data := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(full, data, 0644); err != nil {
			return err
		}
	}
	return nil
}

// DetectChanges reports the fingerprint that a build would use. It is handy
// for watch loops that want to say "nothing changed" without rendering.
func (s *Site) DetectChanges() (string, error) {
	s.resetDependencyHashes()
	return s.fingerprint()
}
