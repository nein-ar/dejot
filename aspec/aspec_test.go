package aspec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGolden(t *testing.T) {
	doc, err := Build("testdata/sample.djot", Default())
	if err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile("testdata/sample.txt")
	if got := RenderText(doc); got != string(want) {
		t.Fatalf("output drifted from testdata/sample.txt:\n%s", got)
	}
	if issues := Check(doc, "."); Failed(issues) {
		t.Fatalf("sample must check clean: %v", issues)
	}
}

func TestConfigChangesLayout(t *testing.T) {
	cfg := Default()
	for k, v := range map[string]string{"width": "40", "indent": "4", "banner": "#", "sentence_gap": "1", "label_format": "section %s"} {
		if err := cfg.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	doc, err := Build("testdata/sample.djot", cfg)
	if err != nil {
		t.Fatal(err)
	}
	out := RenderText(doc)
	for _, want := range []string{strings.Repeat("#", 40), "section 1 -- TRANSPORT", "    1.1  Framing"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for i, l := range strings.Split(out, "\n") {
		// code is verbatim and never wrapped, check reports it instead
		if len([]rune(l)) > 40 && !strings.Contains(l, "verb *(SP") {
			t.Errorf("line %d is wider than the configured width: %q", i+1, l)
		}
	}
	if cfg.Set("width", "3") == nil || cfg.Set("nope", "1") == nil {
		t.Error("bad settings must be rejected")
	}
}

func TestLoadConfigKeepsDefaults(t *testing.T) {
	p := write(t, t.TempDir(), "a.toml", "[text]\nwidth = 60\n")
	c, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Text.Width != 60 || c.Text.Banner != "=" || c.Text.Indent != 2 {
		t.Fatalf("file must only override what it names: %+v", c.Text)
	}
}

func TestIncludesAndVariables(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "part.djot", "%-name = \"Wire\"-%\n\nincluded %-name-%\n")
	main := write(t, dir, "main.djot", "# One\n\n%- include part.djot -%\n\nafter %-name-%\n")
	doc, err := Build(main, Default())
	if err != nil {
		t.Fatal(err)
	}
	out := RenderText(doc)
	if !strings.Contains(out, "included Wire") || !strings.Contains(out, "after Wire") {
		t.Fatalf("include or variable lost:\n%s", out)
	}
	if got := doc.Src.Pos[len(doc.Src.Pos)-1]; got.File != main {
		t.Fatalf("positions must name the file a line came from, got %v", got)
	}
}

func TestExpandErrors(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "a.djot", "%- include b.djot -%\n")
	write(t, dir, "b.djot", "%- include a.djot -%\n")
	if _, err := Expand(a); err == nil || !strings.Contains(err.Error(), "circular") {
		t.Errorf("cycle not caught: %v", err)
	}
	d := write(t, dir, "d.djot", "%-x = \"1\"-%\n%-x = \"2\"-%\n")
	if _, err := Expand(d); err == nil || !strings.Contains(err.Error(), "already defined") {
		t.Errorf("duplicate definition not caught: %v", err)
	}
	m := write(t, dir, "m.djot", "%- include nope.djot -%\n")
	if _, err := Expand(m); err == nil {
		t.Error("missing include not caught")
	}
}

func TestTwiceIncludedIsNotACycle(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "p.djot", "shared\n")
	m := write(t, dir, "m.djot", "%- include p.djot -%\n%- include p.djot -%\n")
	if _, err := Expand(m); err != nil {
		t.Fatal(err)
	}
}

func TestCheckFindings(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, "bad.djot", "# One\n\nsee %-nowhere-%\n\n### Skipped\n\ntext[^1]\n\n## Same\n\nx\n\n## Same\n\ny\n")
	doc, err := Build(p, Default())
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, i := range Check(doc, dir) {
		all = append(all, i.Msg)
	}
	joined := strings.Join(all, "\n")
	for _, want := range []string{"undefined reference nowhere", "skips a level", "used twice", "footnote [1]"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing finding %q in\n%s", want, joined)
		}
	}
}

func TestSequence(t *testing.T) {
	ok := [][2][]int{{nil, {1}}, {{1}, {1, 1}}, {{1}, {1, 0}}, {{1, 1}, {1, 2}}, {{1, 2}, {2}}, {{1, 2, 3}, {1, 3}}, {{2, 1}, {2, 2}}}
	for _, c := range ok {
		if why := sequenceError(c[0], c[1]); why != "" {
			t.Errorf("%v after %v rejected: %s", c[1], c[0], why)
		}
	}
	bad := [][2][]int{{nil, {2}}, {{1}, {3}}, {{1}, {1, 2}}, {{1, 1}, {1, 3}}, {{1, 2}, {1, 2}}, {{1, 1}, {2, 2}}}
	for _, c := range bad {
		if sequenceError(c[0], c[1]) == "" {
			t.Errorf("%v after %v accepted", c[1], c[0])
		}
	}
}

const textSpec = `%- one = "Sect.  1" -%
========================================================================
%-one-% -- ONE
========================================================================

  %- one_a = "Sect.  1.1" -%
  1.1  First

    see %-one_b-% and %-gone-%

  %- one_b = "Sect.  1.3" -%
  1.2  Second
`

func TestCheckText(t *testing.T) {
	dir := t.TempDir()
	src, err := Expand(write(t, dir, "spec.txt", textSpec))
	if err != nil {
		t.Fatal(err)
	}
	var msgs []string
	for _, i := range CheckText(src, Default(), dir) {
		msgs = append(msgs, i.Msg)
	}
	joined := strings.Join(msgs, "\n")
	for _, want := range []string{"undefined reference gone", "one_b says 1.3 but the heading below disagrees", "one_b is 1.3"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "one_a") || strings.Contains(joined, "one is") {
		t.Errorf("correct definitions reported:\n%s", joined)
	}
}

func TestSync(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "code.go", "send(\"BADARG\")\nsend(\"GONE\")\n")
	cfg := Default()
	cfg.Check.Syncs = []Sync{{
		Name: "codes", Spec: `code=([A-Z]+)`, Need: "both", Ignore: []string{"SKIP"},
		Code: []Finder{{Glob: "*.go", Regex: `send\("([A-Z]+)"\)`}},
	}}
	lines := []string{"ERR code=BADARG", "ERR code=NOPE", "ERR code=SKIP"}
	var msgs []string
	for _, i := range RunSyncs(cfg, lines, func(n int) string { return "x" }, dir) {
		msgs = append(msgs, i.Msg)
	}
	joined := strings.Join(msgs, "\n")
	if !strings.Contains(joined, "the spec has NOPE") || !strings.Contains(joined, "the code has GONE") {
		t.Fatalf("both directions must report:\n%s", joined)
	}
	if strings.Contains(joined, "SKIP") || strings.Contains(joined, "BADARG") {
		t.Fatalf("ignored or matching names reported:\n%s", joined)
	}
}

func TestSentenceGap(t *testing.T) {
	r := &renderer{t: Default().Text}
	got := r.wrap("It works. Really, e.g. so. See 1. Then go.", 80)
	if want := "It works.  Really, e.g. so.  See 1. Then go."; got[0] != want {
		t.Fatalf("got %q want %q", got[0], want)
	}
}
