package aspec

import (
	"strings"

	. "github.com/nein-ar/dejot/ast"
)

// nbsp stands in for spaces that must not wrap, such as the ones inside
// code spans. It is turned back into a space once wrapping is done
const nbsp = " "

// reader gives text access to a parsed document
type reader struct {
	doc *Document
	cfg Text
}

func (r reader) bytes(start, end int32) string {
	if start == -1 && end == -1 {
		return ""
	}
	if start < 0 {
		return string(r.doc.Extra[^start : end+1])
	}
	return string(r.doc.Source[start : end+1])
}

func (r reader) raw(n Node) string { return r.bytes(n.Start, n.End) }

// attr is one entry of a node's attribute list
type attr struct {
	key, val string
	id       bool
	class    bool
	explicit bool // written by the author, not derived from the heading
}

func (r reader) attrs(idx int32) []attr {
	n := r.doc.Nodes[idx]
	if n.Attr < 0 {
		return nil
	}
	var out []attr
	for j := uint16(0); j < n.AttrCount; j++ {
		a := r.doc.Attributes[n.Attr+int32(j)]
		v := r.bytes(a.ValStart, a.ValEnd)
		switch a.KeyStart {
		case AttrKeyID:
			out = append(out, attr{val: v, id: true, explicit: a.ValStart >= 0})
		case AttrKeyClass:
			for _, c := range strings.Fields(v) {
				out = append(out, attr{val: c, class: true})
			}
		case AttrKeyFormat:
			out = append(out, attr{key: "format", val: v})
		default:
			out = append(out, attr{key: r.bytes(a.KeyStart, a.KeyEnd), val: v})
		}
	}
	return out
}

func (r reader) hasClass(idx int32, class string) bool {
	for _, a := range r.attrs(idx) {
		if a.class && a.val == class {
			return true
		}
	}
	return false
}

func (r reader) children(idx int32) []int32 {
	var out []int32
	for c := r.doc.Nodes[idx].Child; c != -1; c = r.doc.Nodes[c].Next {
		out = append(out, c)
	}
	return out
}

var punct = map[string]string{
	"–": "-", "—": "--", "…": "...",
	"“": `"`, "”": `"`, "‘": "'", "’": "'",
}

// inline flattens inline nodes to text with the configured emphasis
func (r reader) inline(idx int32) string {
	n := r.doc.Nodes[idx]
	switch n.Type {
	case NodeStr, NodeRawInline:
		return r.raw(n)
	case NodeSoftBreak:
		return " "
	case NodeHardBreak:
		return "\n"
	case NodeNonBreakingSpace:
		return nbsp
	case NodeVerbatim:
		return strings.ReplaceAll(r.raw(n), " ", nbsp)
	case NodeSmartPunctuation:
		s := r.raw(n)
		if v, ok := punct[s]; ok {
			return v
		}
		return s
	case NodeFootnoteReference:
		if i := int(n.Data); i >= 0 && i < len(r.doc.UsedFootnotes) {
			return "[" + r.doc.UsedFootnotes[i] + "]"
		}
		return "[?]"
	case NodeImage:
		return ""
	case NodeDoubleQuoted:
		return `"` + r.flat(idx) + `"`
	case NodeSingleQuoted:
		return "'" + r.flat(idx) + "'"
	case NodeStrong:
		switch r.cfg.Strong {
		case "upper":
			return strings.ToUpper(r.flat(idx))
		case "star":
			return "*" + r.flat(idx) + "*"
		}
	case NodeEmph:
		if r.cfg.Emph == "underscore" {
			return "_" + r.flat(idx) + "_"
		}
	}
	return r.flat(idx)
}

func (r reader) flat(idx int32) string {
	var b strings.Builder
	for _, c := range r.children(idx) {
		b.WriteString(r.inline(c))
	}
	return b.String()
}

// plain is the text of a node with no layout, used for titles and ids
func (r reader) plain(idx int32) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(r.flat(idx), nbsp, " ")), " ")
}
