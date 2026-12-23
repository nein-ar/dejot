package ssg

import (
	"bytes"
	htmltmpl "html/template"
	"regexp"
	"strings"

	"github.com/nein-ar/dejot/aspec"
	"github.com/nein-ar/dejot/params"
	"github.com/nein-ar/dejot/render/html"
)

// A theme takes over the rendering of an element with a template in _markup,
// named after its kind and, when more specific, its language or class:
// _markup/codeblock-mermaid.html, _markup/link-preview.html, _markup/image.html.
// The template gets .Element and .Page. This is what Hugo does with render
// hooks and shortcodes together.

// HookContext is what a markup template receives
type HookContext struct {
	Site    *Site
	Page    *Page
	Element html.Element
	// Inner is the rendered content of the element
	Inner htmltmpl.HTML
	// Ordinal counts the elements this template rendered on the page, from 0
	Ordinal int
}

var hookDirs = []string{"_markup/", "_default/_markup/"}

type pageHooks struct {
	site    *Site
	page    *Page
	ts      *templates
	counts  map[string]int
	current struct{ name, use string }
}

func (h *pageHooks) find(kind, lang string, classes []string) (name, use string) {
	variants := classes
	if lang != "" {
		variants = append([]string{lang}, classes...)
	}
	for _, v := range variants {
		for _, dir := range hookDirs {
			if n := dir + kind + "-" + v; h.ts.has(n) {
				return n, v
			}
		}
	}
	for _, dir := range hookDirs {
		if n := dir + kind; h.ts.has(n) {
			return n, ""
		}
	}
	return "", ""
}

func (h *pageHooks) Wants(kind, lang string, classes []string) bool {
	name, use := h.find(kind, lang, classes)
	if name != "" {
		h.current.name, h.current.use = name, use
		return true
	}
	if kind == "codeblock" && lang != "" {
		h.page.use("code")
	}
	return kind == "symbol" && h.site.Config.Symbol != nil
}

func (h *pageHooks) Render(e html.Element) (string, error) {
	name, use := h.find(e.Kind, e.Lang, e.Classes)
	if name == "" {
		// only symbols are rendered without a template
		if e.Kind == "symbol" {
			if r, ok := h.site.Config.Symbol(e.Text); ok {
				return htmltmpl.HTMLEscapeString(r), nil
			}
			return htmltmpl.HTMLEscapeString(":" + e.Text + ":"), nil
		}
		return "", nil
	}
	if use != "" {
		h.page.use(use)
	}
	n := h.counts[name]
	h.counts[name] = n + 1
	out, err := h.ts.execute(name, &HookContext{
		Site: h.site, Page: h.page, Element: e, Inner: htmltmpl.HTML(e.Inner), Ordinal: n,
	})
	return string(out), err
}

const (
	tocFirstLevel = 2
	tocLastLevel  = 3
	summaryWords  = 70
)

// renderContent turns the Djot of a page into its content, table of contents
// and summary
func (s *Site) renderContent(p *Page, ts *templates) error {
	if len(bytes.TrimSpace(p.Raw)) == 0 {
		return nil
	}
	doc, err := aspec.Compile(p.Raw, sourceDir(p), aspec.Default())
	if err != nil {
		return err
	}
	r := html.NewHTMLRenderer(doc.AST, params.Params{})
	r.Hooks = &pageHooks{site: s, page: p, ts: ts, counts: make(map[string]int)}
	if s.Config.FootnoteReturn != "" {
		r.Backlink = s.Config.FootnoteReturn
	}
	var buf bytes.Buffer
	if err := r.Render(&buf); err != nil {
		return err
	}
	p.Content = buf.String()
	if strings.Contains(p.Content, `class="math `) {
		p.use("math")
	}
	p.TOC = tableOfContents(r.Headings())
	if p.Summary == "" {
		p.Summary = summarize(p.Content)
	}
	return nil
}

func tableOfContents(headings []html.Heading) htmltmpl.HTML {
	var b strings.Builder
	depth := 0
	for _, h := range headings {
		if h.Level < tocFirstLevel || h.Level > tocLastLevel {
			continue
		}
		want := h.Level - tocFirstLevel + 1
		if want > depth {
			for ; depth < want; depth++ {
				b.WriteString("<ul><li>")
			}
		} else {
			for ; depth > want; depth-- {
				b.WriteString("</li></ul>")
			}
			b.WriteString("</li><li>")
		}
		b.WriteString(`<a href="#` + htmltmpl.HTMLEscapeString(h.ID) + `">` + htmltmpl.HTMLEscapeString(h.Text) + `</a>`)
	}
	for ; depth > 0; depth-- {
		b.WriteString("</li></ul>")
	}
	if b.Len() == 0 {
		return ""
	}
	return htmltmpl.HTML(`<nav id="TableOfContents">` + b.String() + `</nav>`)
}

var (
	headingElement = regexp.MustCompile(`(?s)<h[1-6][^>]*>.*?</h[1-6]>`)
	skippedElement = regexp.MustCompile(`(?s)<(script|style|pre|figure)[^>]*>.*?</(script|style|pre|figure)>`)
	anyTag         = regexp.MustCompile(`<[^>]*>`)
	entities       = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&nbsp;", " ", "&amp;", "&")
)

// summarize takes the first words of the text of a page
func summarize(content string) string {
	text := headingElement.ReplaceAllString(content, " ")
	text = skippedElement.ReplaceAllString(text, " ")
	words := strings.Fields(entities.Replace(anyTag.ReplaceAllString(text, " ")))
	if len(words) <= summaryWords {
		return strings.Join(words, " ")
	}
	return strings.Join(words[:summaryWords], " ") + "…"
}
