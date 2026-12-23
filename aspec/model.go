package aspec

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	. "github.com/nein-ar/dejot/ast"
	"github.com/nein-ar/dejot/parser"
)

// Heading is one entry of the outline
type Heading struct {
	Node     int32 // the section node, its first child is the heading
	Level    int
	Number   string // empty for unnumbered headings
	ID       string
	Title    string
	Explicit bool
	Parent   *Heading
}

// Label is how the rest of the document cites this heading
func (h *Heading) Label(format string) string {
	return fmt.Sprintf(format, h.Number)
}

// Doc is a parsed document with its outline and every reference resolved
type Doc struct {
	Cfg     Config
	Src     *Source
	AST     *Document
	Text    []byte
	Outline []*Heading
	Labels  map[string]string
	Missing []Missing
	Dupes   []string
}

// Build expands, numbers and resolves the file at path
func Build(path string, cfg Config) (*Doc, error) {
	src, err := Expand(path)
	if err != nil {
		return nil, err
	}
	return BuildSource(src, cfg), nil
}

// BuildSource parses twice. The first pass only exists to number the
// headings, because a reference can point at a section further down
func BuildSource(src *Source, cfg Config) *Doc {
	first, _ := src.Resolve(nil)
	probe := parser.Parse(first)
	outline, _ := numberOutline(reader{probe, cfg.Text})

	labels := map[string]string{}
	for _, h := range outline {
		if h.Number != "" {
			labels[h.ID] = h.Label(cfg.Text.LabelFormat)
		}
	}

	// a label is one unit, so the spaces inside it must survive wrapping
	for id, l := range labels {
		labels[id] = strings.ReplaceAll(l, " ", nbsp)
	}

	text, miss := src.Resolve(labels)
	doc := parser.Parse(text)
	out, dupes := numberOutline(reader{doc, cfg.Text})
	for id, l := range labels {
		labels[id] = strings.ReplaceAll(l, nbsp, " ")
	}
	return &Doc{Cfg: cfg, Src: src, AST: doc, Text: text, Outline: out, Labels: labels, Missing: miss, Dupes: dupes}
}

// slug keeps letters and digits only, which is how heading ids have always
// been spelled in WIRE references
func slug(s string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(s) {
		if c < unicode.MaxASCII && (unicode.IsLetter(c) || unicode.IsDigit(c)) {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// numberOutline walks nested sections, numbering them like the spec does:
// 1, 1.1, 1.1.1. An id is the slug of the title joined to the id of the
// parent, unless the author gave one
func numberOutline(r reader) (out []*Heading, dupes []string) {
	seen := map[string]bool{}
	var count []int

	var walk func(idx int32, parent *Heading)
	walk = func(idx int32, parent *Heading) {
		for _, c := range r.children(idx) {
			n := r.doc.Nodes[c]
			if n.Type != NodeSection {
				continue
			}
			kids := r.children(c)
			if len(kids) == 0 || r.doc.Nodes[kids[0]].Type != NodeHeading {
				walk(c, parent)
				continue
			}
			head := kids[0]
			h := &Heading{Node: c, Level: int(r.doc.Nodes[head].Level), Title: r.plain(head), Parent: parent}

			for _, a := range append(r.attrs(c), r.attrs(head)...) {
				if a.id && a.explicit {
					h.ID, h.Explicit = a.val, true
				}
			}
			if !h.Explicit {
				h.ID = slug(h.Title)
				if parent != nil && parent.ID != "" {
					h.ID = parent.ID + "_" + h.ID
				}
			}

			if !r.hasClass(c, "unnumbered") && !r.hasClass(head, "unnumbered") {
				for len(count) < h.Level {
					count = append(count, 0)
				}
				count = count[:h.Level]
				count[h.Level-1]++
				parts := make([]string, h.Level)
				for i := range parts {
					parts[i] = strconv.Itoa(count[i])
				}
				h.Number = strings.Join(parts, ".")
			}
			if h.ID != "" && seen[h.ID] {
				dupes = append(dupes, h.ID)
			}
			seen[h.ID] = true
			out = append(out, h)
			walk(c, h)
		}
	}
	walk(0, nil)
	return out, dupes
}

// Compile builds a document from text that has no file of its own, such as
// the body of a page. base anchors relative includes. Unlike Build it fails
// on a reference nothing answers, because there is nobody to read a report
func Compile(raw []byte, base string, cfg Config) (*Doc, error) {
	src, err := ExpandBytes(raw, filepath.Join(base, "(inline)"))
	if err != nil {
		return nil, err
	}
	d := BuildSource(src, cfg)
	if len(d.Missing) > 0 {
		m := d.Missing[0]
		return nil, fmt.Errorf("%s: undefined reference %s", m.At, m.Name)
	}
	return d, nil
}
