package html

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/nein-ar/dejot/params"
	"github.com/nein-ar/dejot/parser"
)

type takes struct{}

func (takes) Wants(kind, lang string, classes []string) bool {
	return lang == "mermaid" || kind == "symbol" || (kind == "link" && len(classes) > 0)
}

func (takes) Render(e Element) (string, error) {
	return fmt.Sprintf("<%s lang=%q text=%q to=%q inner=%q>", e.Kind, e.Lang, e.Text, e.Destination, e.Inner), nil
}

func TestHooksAndHeadings(t *testing.T) {
	src := "# One\n\n## Two\n\n:smile: [the *docs*](/d){.prev} [plain](/p) note[^a]\n\n[^a]: said\n\n``` mermaid\ngraph TD\n```\n"
	r := NewHTMLRenderer(parser.Parse([]byte(src)), params.Params{})
	r.Hooks, r.Backlink = takes{}, "^"
	var b bytes.Buffer
	if err := r.Render(&b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<symbol lang="" text="smile"`,
		`<link lang="" text="the docs" to="/d" inner="the <strong>docs</strong>">`,
		`<a href="/p">plain</a>`,
		`<codeblock lang="mermaid" text="graph TD\n"`,
		`role="doc-backlink">^</a>`,
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %s in:\n%s", want, b.String())
		}
	}
	got := fmt.Sprint(r.Headings())
	if want := "[{1 One One} {2 Two Two}]"; got != want {
		t.Errorf("headings %s, want %s", got, want)
	}
}
