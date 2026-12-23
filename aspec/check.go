package aspec

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Issue is one finding. Warnings are worth reading but never fail a build
type Issue struct {
	At   string
	Msg  string
	Warn bool
}

func (i Issue) String() string {
	kind := "error"
	if i.Warn {
		kind = "warning"
	}
	return fmt.Sprintf("%s: %s: %s", i.At, kind, i.Msg)
}

// Failed reports whether any issue is an error
func Failed(issues []Issue) bool {
	for _, i := range issues {
		if !i.Warn {
			return true
		}
	}
	return false
}

// Check validates a Djot document: references, ids, outline shape,
// footnotes, the layout width and the syncs of the config. root anchors the
// code globs of those syncs
func Check(d *Doc, root string) []Issue {
	var out []Issue
	for _, m := range d.Missing {
		out = append(out, Issue{m.At.String(), "undefined reference " + m.Name, false})
	}
	for _, id := range d.Dupes {
		out = append(out, Issue{d.Src.Pos[0].File, "heading id " + id + " is used twice, give one an explicit {#id}", false})
	}
	for _, h := range d.Outline {
		if h.Level > 1 && (h.Parent == nil || h.Level > h.Parent.Level+1) {
			out = append(out, Issue{d.Src.Pos[0].File, fmt.Sprintf("heading %q skips a level", h.Title), false})
		}
	}
	for _, name := range d.AST.UsedFootnotes {
		if _, ok := d.AST.FootnoteContent[name]; !ok {
			out = append(out, Issue{d.Src.Pos[0].File, "footnote [" + name + "] is cited but never defined", false})
		}
	}

	text := RenderText(d)
	lines := strings.Split(text, "\n")
	out = append(out, widthIssues(lines, d.Cfg.Check.Width, func(i int) string { return fmt.Sprintf("rendered:%d", i+1) })...)
	out = append(out, RunSyncs(d.Cfg, lines, func(i int) string { return fmt.Sprintf("rendered:%d", i+1) }, root)...)
	return out
}

func widthIssues(lines []string, limit int, at func(int) string) []Issue {
	var out []Issue
	if limit <= 0 {
		return nil
	}
	for i, l := range lines {
		if n := utf8.RuneCountInString(l); n > limit {
			out = append(out, Issue{at(i), fmt.Sprintf("line is %d columns, the limit is %d", n, limit), true})
		}
	}
	return out
}

var numRe = regexp.MustCompile(`^.*?(\d+(?:\.\d+)*)$`)

// CheckText validates a spec that is written as laid out text and only uses
// aspec for its macros, which is how WIRE itself is kept. Section numbers
// live in definitions placed above each heading, so the check is that every
// definition agrees with the heading under it and that the numbers run
// without gaps
func CheckText(s *Source, cfg Config, root string) []Issue {
	var out []Issue
	at := func(i int) string { return s.Pos[i].String() }

	index := map[Pos]int{}
	for i, p := range s.Pos {
		index[p] = i
	}
	heading := regexpOrNil(cfg.Check.Heading)

	type def struct {
		name string
		pos  Pos
	}
	var defs []def
	for name, pos := range s.Defs {
		defs = append(defs, def{name, pos})
	}
	sort.Slice(defs, func(i, j int) bool {
		if defs[i].pos.File != defs[j].pos.File {
			return defs[i].pos.File < defs[j].pos.File
		}
		return defs[i].pos.Line < defs[j].pos.Line
	})

	var prev []int
	for _, d := range defs {
		m := numRe.FindStringSubmatch(s.Vars[d.name])
		if m == nil || !strings.HasPrefix(s.Vars[d.name], strings.TrimSuffix(cfg.Text.LabelFormat, "%s")) {
			continue
		}
		num := m[1]

		// the heading is the first line after the definition, past a
		// banner rule
		i := nextLine(s, index, d.pos)
		for i >= 0 && i < len(s.Lines) && isRule(s.Lines[i]) {
			i++
		}
		if i < 0 || i >= len(s.Lines) {
			out = append(out, Issue{d.pos.String(), d.name + " has no heading below it", false})
			continue
		}
		line := s.Lines[i]
		switch {
		case !strings.Contains(num, "."):
			if !citesName(line, d.name) {
				out = append(out, Issue{d.pos.String(), d.name + " is " + num + " but the banner below does not cite it", false})
			}
		case heading != nil:
			if h := heading.FindStringSubmatch(line); h == nil || h[1] != num {
				out = append(out, Issue{d.pos.String(), d.name + " says " + num + " but the heading below disagrees", false})
			}
		}

		cur := parseNumber(num)
		if cur != nil {
			if why := sequenceError(prev, cur); why != "" {
				out = append(out, Issue{d.pos.String(), fmt.Sprintf("%s is %s, %s", d.name, num, why), false})
			}
			prev = cur
		}
	}

	for _, r := range s.Refs() {
		if _, ok := s.Vars[r.Name]; !ok {
			out = append(out, Issue{r.At.String(), "undefined reference " + r.Name, false})
		}
	}

	used := map[string]bool{}
	for _, r := range s.Refs() {
		used[r.Name] = true
	}
	for _, d := range defs {
		if cfg.Check.Unused && !used[d.name] && d.name != "version" {
			out = append(out, Issue{d.pos.String(), d.name + " is defined but never cited", true})
		}
	}

	resolved, _ := s.Resolve(nil)
	rlines := strings.Split(strings.TrimRight(string(resolved), "\n"), "\n")
	out = append(out, widthIssues(rlines, cfg.Check.Width, at)...)
	out = append(out, RunSyncs(cfg, rlines, at, root)...)
	return out
}

func regexpOrNil(src string) *regexp.Regexp {
	if src == "" {
		return nil
	}
	return regexp.MustCompile(src)
}

func nextLine(s *Source, index map[Pos]int, p Pos) int {
	for l := p.Line + 1; l < p.Line+64; l++ {
		if i, ok := index[Pos{p.File, l}]; ok {
			return i
		}
	}
	return -1
}

func isRule(l string) bool {
	l = strings.TrimSpace(l)
	return len(l) >= 8 && strings.Trim(l, "=") == ""
}

func citesName(line, name string) bool {
	for _, m := range refRe.FindAllStringSubmatch(line, -1) {
		if m[1] == name {
			return true
		}
	}
	return false
}

// parseNumber splits 3.2.1 into parts. Numbers with a letter suffix are
// appendix style and skipped by the caller
func parseNumber(s string) []int {
	var out []int
	for _, p := range strings.Split(s, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// sequenceError says why cur cannot follow prev: it must be the next
// sibling, the first child or the next sibling of an ancestor
func sequenceError(prev, cur []int) string {
	if prev == nil {
		if len(cur) == 1 && cur[0] == 1 {
			return ""
		}
		return "the first section must be 1"
	}
	last := cur[len(cur)-1]
	switch {
	case len(cur) == len(prev)+1 && equal(cur[:len(prev)], prev):
		if last > 1 {
			return "the first child must be 0 or 1"
		}
	case len(cur) <= len(prev) && equal(cur[:len(cur)-1], prev[:len(cur)-1]):
		if last != prev[len(cur)-1]+1 {
			return fmt.Sprintf("expected %s", joinNumber(append(append([]int{}, prev[:len(cur)-1]...), prev[len(cur)-1]+1)))
		}
	default:
		return "it does not follow " + joinNumber(prev)
	}
	return ""
}

func equal(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func joinNumber(n []int) string {
	parts := make([]string, len(n))
	for i, v := range n {
		parts[i] = strconv.Itoa(v)
	}
	return strings.Join(parts, ".")
}

// RunSyncs compares the names the spec uses with the names code uses
func RunSyncs(cfg Config, lines []string, at func(int) string, root string) []Issue {
	var out []Issue
	for _, s := range cfg.Check.Syncs {
		spec, err := regexp.Compile(s.Spec)
		if err != nil {
			out = append(out, Issue{"config", s.Name + ": " + err.Error(), false})
			continue
		}
		inSpec := map[string]string{}
		for i, l := range lines {
			for _, m := range spec.FindAllStringSubmatch(l, -1) {
				if len(m) > 1 && inSpec[m[1]] == "" {
					inSpec[m[1]] = at(i)
				}
			}
		}

		inCode := map[string]string{}
		for _, f := range s.Code {
			found, err := findNames(root, f)
			if err != nil {
				out = append(out, Issue{"config", s.Name + ": " + err.Error(), false})
			}
			for n, where := range found {
				inCode[n] = where
			}
		}

		ignore := map[string]bool{}
		for _, n := range s.Ignore {
			ignore[n] = true
		}
		need := s.Need
		if need == "" {
			need = "code"
		}
		for _, n := range sortedKeys(inSpec) {
			if _, ok := inCode[n]; !ok && !ignore[n] && need != "spec" {
				out = append(out, Issue{inSpec[n], fmt.Sprintf("%s: the spec has %s, no code does", s.Name, n), false})
			}
		}
		if need != "code" {
			for _, n := range sortedKeys(inCode) {
				if _, ok := inSpec[n]; !ok && !ignore[n] {
					out = append(out, Issue{inCode[n], fmt.Sprintf("%s: the code has %s, the spec does not", s.Name, n), false})
				}
			}
		}
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// findNames greps every file the glob matches. A glob with ** matches at
// any depth, anything else follows filepath.Match
func findNames(root string, f Finder) (map[string]string, error) {
	re, err := regexp.Compile(f.Regex)
	if err != nil {
		return nil, err
	}
	dir, pat := filepath.Split(filepath.Join(root, f.Glob))
	deep := strings.Contains(f.Glob, "**")
	if deep {
		dir = filepath.Join(root, strings.Split(f.Glob, "**")[0])
		pat = filepath.Base(f.Glob)
	}

	var files []string
	if deep {
		_ = filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				if ok, _ := filepath.Match(pat, e.Name()); ok {
					files = append(files, p)
				}
			}
			return nil
		})
	} else {
		files, _ = filepath.Glob(filepath.Join(dir, pat))
	}

	found := map[string]string{}
	for _, p := range files {
		raw, err := os.ReadFile(p)
		if err != nil {
			return found, err
		}
		for i, l := range strings.Split(string(raw), "\n") {
			for _, m := range re.FindAllStringSubmatch(l, -1) {
				if len(m) > 1 && found[m[1]] == "" {
					found[m[1]] = fmt.Sprintf("%s:%d", p, i+1)
				}
			}
		}
	}
	return found, nil
}
