package html

import (
	"bytes"
	"strings"

	. "github.com/nein-ar/dejot/ast"
)

// Element is what a hook is told about one element it renders itself
type Element struct {
	Kind        string // codeblock, div, span, link, image, symbol or heading
	Lang        string // the language of a code block
	Classes     []string
	ID          string
	Attrs       map[string]string
	Level       int
	Text        string // the plain text, or the source of a code block
	Inner       string // the children, rendered
	Destination string // where a link or an image points
}

// Hooks lets a caller render elements its own way. Wants is asked first, so
// that nothing is prepared for the elements nobody takes over
type Hooks interface {
	Wants(kind, lang string, classes []string) bool
	Render(e Element) (string, error)
}

// Heading is one entry of a table of contents
type Heading struct {
	Level int
	ID    string
	Text  string
}

var hookKinds = map[NodeType]string{
	NodeCodeBlock: "codeblock",
	NodeDiv:       "div",
	NodeSpan:      "span",
	NodeLink:      "link",
	NodeImage:     "image",
	NodeSymb:      "symbol",
	NodeHeading:   "heading",
}

// Headings are those met by the last render, in document order
func (r *HTMLRenderer) Headings() []Heading { return r.headings }

func (r *HTMLRenderer) attrs(idx int32) (id string, classes []string, rest map[string]string) {
	rest = make(map[string]string)
	node := r.doc.Nodes[idx]
	if node.Attr == -1 {
		return
	}
	for j := uint16(0); j < node.AttrCount; j++ {
		attr := r.doc.Attributes[node.Attr+int32(j)]
		switch attr.KeyStart {
		case AttrKeyID:
			id = string(r.getAttrVal(attr))
		case AttrKeyClass:
			classes = append(classes, strings.Fields(string(r.getAttrVal(attr)))...)
		case AttrKeyFormat:
		default:
			rest[string(r.doc.Source[attr.KeyStart:attr.KeyEnd+1])] = string(r.getAttrVal(attr))
		}
	}
	return
}

func (r *HTMLRenderer) level(idx int32) int {
	node := r.doc.Nodes[idx]
	if node.Level != 0 {
		return int(node.Level)
	}
	return int(node.Data & 0xFFFF)
}

func (r *HTMLRenderer) plainText(idx int32) string {
	var b strings.Builder
	r.extractPlainText(&b, idx)
	return b.String()
}

// hooked renders a node through the hooks, and says whether they took it
func (r *HTMLRenderer) hooked(idx int32) (string, bool) {
	node := r.doc.Nodes[idx]
	kind, ok := hookKinds[node.Type]
	if !ok || r.Hooks == nil || r.err != nil {
		return "", false
	}
	id, classes, rest := r.attrs(idx)
	n := Element{Kind: kind, ID: id, Classes: classes, Attrs: rest}
	if node.Type == NodeCodeBlock && len(classes) > 0 {
		n.Lang, n.Classes = classes[0], classes[1:]
	}
	if !r.Hooks.Wants(n.Kind, n.Lang, n.Classes) {
		return "", false
	}

	skip := int32(-1)
	switch node.Type {
	case NodeCodeBlock, NodeSymb:
		n.Text = string(r.getBytes(node.Start, node.End))
	case NodeLink, NodeImage:
		skip = r.findChildType(idx, NodeUrl)
		if skip == -1 {
			skip = r.findChildType(idx, NodeEmail)
		}
		if skip != -1 {
			url := r.doc.Nodes[skip]
			n.Destination = string(unescapeString(normalizeDestination(r.getBytes(url.Start, url.End))))
		}
		n.Text = r.getImageAltText(idx, skip)
	default:
		n.Text = r.plainText(idx)
	}
	if node.Type == NodeHeading {
		n.Level = r.level(idx)
		if n.ID == "" {
			n.ID = r.section
		}
	}
	switch node.Type {
	case NodeCodeBlock, NodeSymb, NodeImage:
	default:
		var b bytes.Buffer
		r.renderChildren(&b, idx, skip)
		n.Inner = b.String()
	}

	out, err := r.Hooks.Render(n)
	if err != nil {
		r.err = err
		return "", true
	}
	return out, true
}
