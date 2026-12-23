package aspec

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	includeRe = regexp.MustCompile(`^\s*%-\s*include\s+(.+?)\s*-%\s*$`)
	defineRe  = regexp.MustCompile(`^\s*%-\s*([A-Za-z_]\w*)\s*=\s*"((?:\\.|[^"\\])*)"\s*-%\s*$`)

	// the space before the closing marker is tolerated because the first
	// WIRE drafts shipped with it
	refRe = regexp.MustCompile(`%-\s*([A-Za-z_]\w*)\s*-%`)
)

// Pos is where an expanded line came from
type Pos struct {
	File string
	Line int
}

func (p Pos) String() string { return fmt.Sprintf("%s:%d", p.File, p.Line) }

// Source is a document after includes and variable definitions are applied.
// References that name no variable are kept, they are section labels that
// only the outline can resolve
type Source struct {
	Lines []string
	Pos   []Pos
	Vars  map[string]string
	Defs  map[string]Pos
}

type expander struct {
	src  *Source
	open map[string]bool
}

// Expand reads path and everything it includes
func Expand(path string) (*Source, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ExpandBytes(raw, path)
}

// ExpandBytes expands text as if it were the file at path, which only names
// it for diagnostics and anchors relative includes
func ExpandBytes(raw []byte, path string) (*Source, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	e := &expander{
		src:  &Source{Vars: map[string]string{}, Defs: map[string]Pos{}},
		open: map[string]bool{abs: true},
	}
	if err := e.run(raw, path); err != nil {
		return nil, err
	}
	s := e.src
	for len(s.Lines) > 0 && strings.TrimSpace(s.Lines[len(s.Lines)-1]) == "" {
		s.Lines, s.Pos = s.Lines[:len(s.Lines)-1], s.Pos[:len(s.Pos)-1]
	}
	return s, nil
}

func (e *expander) run(raw []byte, file string) error {
	dir := filepath.Dir(file)
	for i, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		at := Pos{file, i + 1}
		line = strings.TrimSuffix(line, "\r")

		if m := includeRe.FindStringSubmatch(line); m != nil {
			if err := e.include(filepath.Join(dir, m[1]), at); err != nil {
				return fmt.Errorf("%s: %w", at, err)
			}
			continue
		}
		if m := defineRe.FindStringSubmatch(line); m != nil {
			if first, dup := e.src.Defs[m[1]]; dup {
				return fmt.Errorf("%s: %s is already defined at %s", at, m[1], first)
			}
			e.src.Vars[m[1]], e.src.Defs[m[1]] = unquote(m[2]), at
			continue
		}
		e.src.Lines, e.src.Pos = append(e.src.Lines, line), append(e.src.Pos, at)
	}
	return nil
}

func (e *expander) include(path string, at Pos) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	if e.open[abs] {
		return fmt.Errorf("circular include of %s", path)
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return fmt.Errorf("include: %w", err)
	}

	// a stack, not a seen set, so a file may be included twice as long as
	// it is not inside itself
	e.open[abs] = true
	defer delete(e.open, abs)

	before := len(e.src.Lines)
	if err := e.run(raw, path); err != nil {
		return err
	}

	// an included file is a set of blocks, so it never glues to its
	// neighbours
	for len(e.src.Lines) > before && strings.TrimSpace(e.src.Lines[before]) == "" {
		e.src.Lines, e.src.Pos = append(e.src.Lines[:before], e.src.Lines[before+1:]...), append(e.src.Pos[:before], e.src.Pos[before+1:]...)
	}
	e.src.Lines, e.src.Pos = append(e.src.Lines, ""), append(e.src.Pos, at)
	return nil
}

func unquote(s string) string {
	return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(s)
}

// Missing is a reference that neither a variable nor a label answers
type Missing struct {
	Name string
	At   Pos
}

// Resolve substitutes variables, then labels. Names still unknown are
// returned and left in the text so the caller decides how loud to be
func (s *Source) Resolve(labels map[string]string) ([]byte, []Missing) {
	var out bytes.Buffer
	var miss []Missing
	for i, line := range s.Lines {
		line = refRe.ReplaceAllStringFunc(line, func(m string) string {
			name := refRe.FindStringSubmatch(m)[1]
			if v, ok := s.Vars[name]; ok {
				return v
			}
			if v, ok := labels[name]; ok {
				return v
			}
			miss = append(miss, Missing{name, s.Pos[i]})
			return m
		})
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.Bytes(), miss
}

// Refs lists every reference name in the source with its position
func (s *Source) Refs() []Missing {
	var all []Missing
	for i, line := range s.Lines {
		for _, m := range refRe.FindAllStringSubmatch(line, -1) {
			all = append(all, Missing{m[1], s.Pos[i]})
		}
	}
	return all
}
