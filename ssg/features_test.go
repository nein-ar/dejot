package ssg

import (
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

func TestThemeFeatures(t *testing.T) {
	cfg, root := testSite(t)
	cfg.Theme = "child"
	cfg.BaseURL = "https://example.org/sub/"
	cfg.Taxonomies = []string{"tags", "kinds"}
	cfg.Paginate = 2
	cfg.Symbol = func(name string) (string, bool) { return "\U0001F604", name == "smile" }
	cfg.Menus = map[string]any{"main": []any{
		map[string]any{"name": "Second", "url": "/b", "weight": 2},
		map[string]any{"name": "First", "url": "/a", "weight": 1},
	}}
	cfg.Funcs = template.FuncMap{"shout": strings.ToUpper}
	cfg.Themes = map[string]fs.FS{
		"parent": fstest.MapFS{
			"layouts/_default/baseof.html": file(`<title>{{ .Title }}</title>{{ if .Page.Uses "mermaid" }}MERMAID{{ end }}{{ block "main" . }}{{ end }}`),
			"layouts/_default/single.html": file(`{{ define "main" }}<single>{{ versioned "theme.css" }} {{ versioned "js/m.js" }} {{ .Page.TOC }}{{ .Content }}</single>{{ end }}`),
			"layouts/_default/list.html": file(`{{ define "main" }}<list n={{ .Paginator.Number }}/{{ .Paginator.Total }} next={{ .Paginator.Next }} links={{ len .Paginator.Links }}>{{ range $i, $u := .Paginator.Links }}{{ if eq $i 0 }}first={{ $u }}{{ end }}{{ end }}` +
				`{{ range .Paginator.Pages }}[{{ .Title }}: {{ .Summary }}]{{ end }}</list>{{ end }}`),
			"layouts/_default/terms.html":            file(`{{ define "main" }}{{ range .Page.Terms }}{{ .Name }}={{ len .Pages }} {{ .Page.RelURL }};{{ end }}{{ end }}`),
			"layouts/_markup/codeblock-mermaid.html": file(`<div class="mermaid">{{ .Element.Text }}</div>{{ .Page.Use "extra" }}{{ shout "hi" }}`),
			"layouts/_markup/link-prev.html":         file(`<prev to="{{ .Element.Destination }}">{{ .Inner }}</prev>`),
			"layouts/404.html":                       file(`{{ define "main" }}missing{{ end }}`),
			"layouts/rss.xml":                        file(`<?xml version="1.0"?><rss>{{ range .Page.RegularPages }}<item>{{ .Permalink }}</item>{{ end }}</rss>`),
			"layouts/sitemap.xml":                    file(`<urlset>{{ range .Site.Pages }}<url>{{ .Permalink }}</url>{{ end }}</urlset>`),
			"static/theme.css":                       file("parent"),
			"static/parent.css":                      file("parent"),
			"static/_use/mermaid/js/m.js":            file("m"),
			"static/_use/extra/js/x.js":              file("x"),
			"static/_use/chart/js/c.js":              file("c"),
		},
		"child": fstest.MapFS{
			"theme.toml":              file(`extends = "parent"`),
			"static/theme.css":        file("child"),
			"archetypes/default.djot": file("---\ntitle: \"{{ .Title }}\"\n---\n"),
			"layouts/partials/x.html": file(`x`),
			"layouts/_default/x.html": file(`{{ define "main" }}{{ partial "x" . }}{{ range .Menus.main }}{{ .Name }},{{ end }}{{ end }}`),
		},
	}
	for name, body := range map[string]string{
		"_index.djot":       "---\ntitle: Home\nlayout: x\n---\n",
		"posts/_index.djot": "---\ntitle: Posts\n---\n",
		"posts/a.djot":      "---\ntitle: A\ndate: 2026-01-03\ntags: [\"Plan 9\"]\n---\n## Part\n\n:smile: [doc](/d){.prev}\n\n``` mermaid\ngraph TD\n```\n",
		"posts/b.djot":      "---\ntitle: B\ndate: 2026-01-02\ntags: [\"Plan 9\"]\n---\nbee\n",
		"posts/c.djot":      "---\ntitle: C\ndate: 2026-01-01\n---\nsea\n",
		"posts/d.djot":      "---\ntitle: D\ndraft: true\n---\n",
		"posts/e.djot":      "---\ntitle: E\ndate: 2999-01-01\n---\n",
	} {
		writeFile(t, filepath.Join(cfg.ContentDir, name), body)
	}

	site, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := site.Build(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cfg.OutputDir, "js/c.js")); !os.IsNotExist(err) {
		t.Errorf("a file of an unused name was written: %v", err)
	}
	for name, wants := range map[string][]string{
		"index.html":              {"<title>Home</title>", "xFirst,Second,"},
		"posts/index.html":        {"n=1/2", "next=/sub/posts/page/2/", "links=2>first=/sub/posts/", "[A: 😄 doc", "[B: bee]"},
		"posts/page/2/index.html": {"n=2/2", "[C: sea]"},
		"posts/a/index.html":      {"/sub/theme.css?v=", "/sub/js/m.js?v=", "MERMAID", "HI", `<div class="mermaid">graph TD`, `<prev to="/d">doc</prev>`, `<nav id="TableOfContents"><ul><li><a href="#Part">Part</a></li></ul></nav>`, "😄"},
		"tags/index.html":         {"Plan 9=2 /sub/tags/plan-9/;"},
		"tags/plan-9/index.html":  {"[A: ", "[B: bee]"},
		"404.html":                {"missing"},
		"kinds/index.html":        {"<title>Kinds</title>"},
		"js/m.js":                 {"m"},
		"js/x.js":                 {"x"},
		"posts/index.xml":         {`<?xml version="1.0"?>`, "<item>https://example.org/sub/posts/a/</item>"},
		"sitemap.xml":             {"<url>https://example.org/sub/tags/plan-9/</url>"},
		"theme.css":               {"child"},
		"parent.css":              {"parent"},
	} {
		out := read(t, filepath.Join(cfg.OutputDir, filepath.FromSlash(name)))
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("%s: missing %q in %q", name, want, out)
			}
		}
	}
	for _, gone := range []string{"posts/d/index.html", "posts/e/index.html"} {
		if exists(filepath.Join(cfg.OutputDir, gone)) {
			t.Errorf("%s was built", gone)
		}
	}

	// a second build of the same sources does nothing, also after a reload
	for range 2 {
		res, err := site.Build()
		if err != nil {
			t.Fatal(err)
		}
		if !res.Skipped {
			t.Fatal("unchanged site was built again")
		}
		if site, err = Load(cfg); err != nil {
			t.Fatal(err)
		}
	}

	dst, err := NewContent(cfg, "posts/hello-there")
	if err != nil {
		t.Fatal(err)
	}
	if out := read(t, dst); !strings.Contains(out, `title: "Hello There"`) {
		t.Fatalf("archetype: %q", out)
	}
	_ = root
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestUntitledIndex(t *testing.T) {
	cfg, _ := testSite(t)
	writeFile(t, filepath.Join(cfg.ContentDir, "posts/_index.djot"), "")
	writeFile(t, filepath.Join(cfg.ContentDir, "posts/a.djot"), "a\n")
	site, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"posts": "", "posts/a": "a"} {
		if got := site.GetPage(name).Title; got != want {
			t.Errorf("title of %s: %q, want %q", name, got, want)
		}
	}
}
