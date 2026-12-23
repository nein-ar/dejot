package aspec

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	. "github.com/nein-ar/dejot/ast"
)

type renderer struct {
	reader
	t       Text
	outline map[int32]*Heading
}

// RenderText lays the document out as plain text in the style of the
// WIRE specification
func RenderText(d *Doc) string {
	t := d.Cfg.Text
	r := &renderer{reader: reader{d.AST, t}, t: t, outline: map[int32]*Heading{}}
	for _, h := range d.Outline {
		r.outline[h.Node] = h
	}

	blocks := r.blocks(r.children(0), t.Width)
	if notes := r.notes(t.Width); notes != nil {
		blocks = append(blocks, notes...)
	}

	var out []string
	for _, b := range blocks {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, b...)
	}
	for i, l := range out {
		out[i] = strings.TrimRight(strings.ReplaceAll(l, nbsp, " "), " ")
	}
	return strings.Join(out, "\n") + "\n"
}

// blocks renders sibling nodes, one slice of lines per block so callers
// decide what separates them
func (r *renderer) blocks(ids []int32, width int) [][]string {
	var out [][]string
	for _, id := range ids {
		if b := r.block(id, width); len(b) > 0 {
			out = append(out, b...)
		}
	}
	return out
}

func (r *renderer) block(id int32, width int) [][]string {
	n := r.doc.Nodes[id]
	switch n.Type {
	case NodeSection:
		return r.section(id, width)
	case NodePara:
		return [][]string{r.wrap(r.flat(id), width)}
	case NodeCodeBlock:
		return [][]string{r.code(id)}
	case NodeRawBlock:
		if f := r.formatOf(id); f == "txt" || f == "text" || f == "aspec" {
			return [][]string{strings.Split(strings.TrimRight(r.raw(n), "\n"), "\n")}
		}
	case NodeBulletList, NodeOrderedList, NodeTaskList:
		return [][]string{r.list(id, width)}
	case NodeDefinitionList:
		return [][]string{r.definitions(id, width)}
	case NodeBlockQuote:
		pad := strings.Repeat(" ", r.t.QuoteIndent) + r.t.QuotePrefix
		inner := r.blocks(r.children(id), width-utf8.RuneCountInString(pad))
		return [][]string{indent(joinBlocks(inner, 1), pad)}
	case NodeDiv:
		return r.div(id, width)
	case NodeTable:
		return [][]string{r.table(id)}
	case NodeThematicBreak:
		return [][]string{{strings.Repeat(r.t.Rule, width)}}
	case NodeFootnote, NodeReference:
		return nil
	}
	return r.blocks(r.children(id), width)
}

func (r *renderer) formatOf(id int32) string {
	for _, a := range r.attrs(id) {
		if a.key == "format" {
			return a.val
		}
	}
	return ""
}

// section is a heading followed by an indented body. Sub sections sit
// inside that body, which is what puts a heading one step left of its text
func (r *renderer) section(id int32, width int) [][]string {
	kids := r.children(id)
	h := r.outline[id]
	if h == nil || len(kids) == 0 || r.doc.Nodes[kids[0]].Type != NodeHeading {
		return r.blocks(kids, width)
	}

	title := r.plain(kids[0])
	var head []string
	switch {
	case h.Level == 1 && r.t.Banner != "":
		if h.Number != "" {
			title = h.Label(r.t.LabelFormat) + r.t.TitleSep + upper(title, r.t.UpperTop)
		}
		bar := strings.Repeat(r.t.Banner, width)
		head = []string{bar, title, bar}
	case h.Number != "":
		head = []string{h.Number + strings.Repeat(" ", r.t.NumberGap) + title}
	default:
		head = []string{title}
	}

	pad := strings.Repeat(" ", r.t.Indent)
	body := r.blocks(kids[1:], width-r.t.Indent)
	out := [][]string{head}
	if len(body) > 0 {
		out = append(out, indent(joinBlocks(body, 1), pad))
	}
	return out
}

func upper(s string, on bool) string {
	if on {
		return strings.ToUpper(s)
	}
	return s
}

func (r *renderer) code(id int32) []string {
	pad := strings.Repeat(" ", r.t.CodeIndent)
	return indent(strings.Split(strings.TrimRight(r.raw(r.doc.Nodes[id]), "\n"), "\n"), pad)
}

func (r *renderer) list(id int32, width int) []string {
	n := r.doc.Nodes[id]
	ordered := n.Type == NodeOrderedList
	next := 1
	if s := int(n.Data >> 16); ordered && s > 0 {
		next = s
	}

	items := r.children(id)
	marks := make([]string, len(items))
	wide := 0
	for i, it := range items {
		switch {
		case ordered:
			marks[i] = fmt.Sprintf(r.t.Ordered, next+i)
		case r.doc.Nodes[it].Type == NodeTaskListItem:
			marks[i] = "[ ]  "
		default:
			marks[i] = r.t.Bullet
		}
		wide = max(wide, utf8.RuneCountInString(marks[i]))
	}

	var out []string
	for i, it := range items {
		if i > 0 {
			for g := 0; g < r.t.ListGap; g++ {
				out = append(out, "")
			}
		}
		body := joinBlocks(r.blocks(r.children(it), width-wide), 1)
		lead := marks[i] + strings.Repeat(" ", wide-utf8.RuneCountInString(marks[i]))
		for j, l := range body {
			if j == 0 {
				out = append(out, lead+l)
			} else {
				out = append(out, indentLine(l, strings.Repeat(" ", wide)))
			}
		}
	}
	return out
}

func (r *renderer) definitions(id int32, width int) []string {
	var out []string
	for _, item := range r.children(id) {
		for _, part := range r.children(item) {
			switch r.doc.Nodes[part].Type {
			case NodeTerm:
				if len(out) > 0 {
					out = append(out, "")
				}
				out = append(out, r.wrap(r.flat(part), width)...)
			case NodeDefinition:
				body := joinBlocks(r.blocks(r.children(part), width-r.t.Indent), 1)
				out = append(out, indent(body, strings.Repeat(" ", r.t.Indent))...)
			}
		}
	}
	return out
}

// div writes admonitions as a label over an indented body and leaves every
// other div transparent
func (r *renderer) div(id int32, width int) [][]string {
	for _, a := range r.attrs(id) {
		if a.class && oneOf(a.val, r.t.Admonitions...) {
			body := joinBlocks(r.blocks(r.children(id), width-r.t.Indent), 1)
			lines := append([]string{strings.ToUpper(a.val) + ":"}, indent(body, strings.Repeat(" ", r.t.Indent))...)
			return [][]string{lines}
		}
	}
	return r.blocks(r.children(id), width)
}

// table keeps to the plain style of the spec: padded columns and a dashed
// rule under the header
func (r *renderer) table(id int32) []string {
	var rows [][]string
	head := false
	for _, row := range r.children(id) {
		if r.doc.Nodes[row].Type != NodeRow {
			continue
		}
		var cells []string
		for _, c := range r.children(row) {
			cells = append(cells, r.plain(c))
			if len(rows) == 0 && r.doc.Nodes[c].Data&1024 != 0 {
				head = true
			}
		}
		rows = append(rows, cells)
	}

	var cols []int
	for _, row := range rows {
		for i, c := range row {
			if i >= len(cols) {
				cols = append(cols, 0)
			}
			cols[i] = max(cols[i], utf8.RuneCountInString(c))
		}
	}
	line := func(row []string) string {
		parts := make([]string, len(cols))
		for i := range cols {
			s := ""
			if i < len(row) {
				s = row[i]
			}
			parts[i] = s + strings.Repeat(" ", cols[i]-utf8.RuneCountInString(s))
		}
		return strings.TrimRight(strings.Join(parts, "   "), " ")
	}

	var out []string
	for i, row := range rows {
		out = append(out, line(row))
		if i == 0 && head {
			rule := make([]string, len(cols))
			for j, w := range cols {
				rule[j] = strings.Repeat("-", w)
			}
			out = append(out, line(rule))
		}
	}
	return out
}

// notes writes footnotes at the end of the document, numbered the way the
// text cites them
func (r *renderer) notes(width int) [][]string {
	used := r.doc.UsedFootnotes
	if len(used) == 0 {
		return nil
	}
	bar := strings.Repeat(r.t.Banner, width)
	out := [][]string{{bar, r.t.NotesTitle, bar}}
	var lines []string
	for _, name := range used {
		idx, ok := r.doc.FootnoteContent[name]
		if !ok {
			continue
		}
		lead := "[" + name + "]  "
		body := joinBlocks(r.blocks(r.children(idx), width-r.t.Indent-utf8.RuneCountInString(lead)), 1)
		for j, l := range body {
			if j == 0 {
				lines = append(lines, lead+l)
			} else {
				lines = append(lines, indentLine(l, strings.Repeat(" ", utf8.RuneCountInString(lead))))
			}
		}
		lines = append(lines, "")
	}
	if len(lines) > 0 {
		out = append(out, indent(lines[:len(lines)-1], strings.Repeat(" ", r.t.Indent)))
	}
	return out
}

func joinBlocks(blocks [][]string, gap int) []string {
	var out []string
	for _, b := range blocks {
		if len(out) > 0 {
			for i := 0; i < gap; i++ {
				out = append(out, "")
			}
		}
		out = append(out, b...)
	}
	return out
}

func indent(lines []string, pad string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = indentLine(l, pad)
	}
	return out
}

// blank lines stay empty so a file never carries trailing spaces
func indentLine(l, pad string) string {
	if strings.TrimSpace(l) == "" {
		return ""
	}
	return pad + l
}

type word struct {
	s   string
	gap int
}

// wrap breaks text into lines of at most width columns. Words are split on
// plain spaces only, so code spans survive as one piece
func (r *renderer) wrap(text string, width int) []string {
	var out []string
	for _, seg := range strings.Split(text, "\n") {
		words := r.words(seg)
		if len(words) == 0 {
			continue
		}
		cur, n := "", 0
		for i, w := range words {
			wl := utf8.RuneCountInString(w.s)
			if cur != "" && n+wl > width {
				out = append(out, cur)
				cur, n = "", 0
			}
			cur += w.s
			n += wl
			if i+1 < len(words) {
				cur += strings.Repeat(" ", w.gap)
				n += w.gap
			}
		}
		out = append(out, strings.TrimRight(cur, " "))
	}
	return out
}

func (r *renderer) words(seg string) []word {
	fields := strings.FieldsFunc(seg, func(c rune) bool { return c == ' ' || c == '\t' })
	out := make([]word, len(fields))
	for i, f := range fields {
		out[i] = word{f, 1}
		if r.t.SentenceGap > 1 && i+1 < len(fields) && r.endsSentence(f) && startsSentence(fields[i+1]) {
			out[i].gap = r.t.SentenceGap
		}
	}
	return out
}

func (r *renderer) endsSentence(w string) bool {
	core := strings.TrimRight(w, `)"'`+" ")
	if !strings.HasSuffix(core, ".") && !strings.HasSuffix(core, "?") && !strings.HasSuffix(core, "!") {
		return false
	}
	low := strings.ToLower(core)
	if oneOf(low, r.t.Abbreviation...) {
		return false
	}

	// 1. and 2.3. are list or section numbers, not sentences
	digits := strings.TrimRight(low, ".")
	return strings.Trim(digits, "0123456789.") != ""
}

func startsSentence(w string) bool {
	c, _ := utf8.DecodeRuneInString(strings.TrimLeft(w, `("'`))
	return unicode.IsUpper(c)
}
