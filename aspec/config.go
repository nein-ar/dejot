package aspec

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Text controls how a document is laid out as plain text. Every default
// reproduces the style of the WIRE specification
type Text struct {
	Width        int      `toml:"width"`         // total columns, banners included
	Indent       int      `toml:"indent"`        // columns added per heading level
	Banner       string   `toml:"banner"`        // fill character of level 1 rules, empty disables them
	LabelFormat  string   `toml:"label_format"`  // how a section number is cited, %s is the number
	TitleSep     string   `toml:"title_sep"`     // between the label and the title of a level 1 heading
	UpperTop     bool     `toml:"upper_top"`     // upper case level 1 titles
	NumberGap    int      `toml:"number_gap"`    // spaces between a number and its title
	SentenceGap  int      `toml:"sentence_gap"`  // spaces after a sentence, 0 keeps the source spacing
	Bullet       string   `toml:"bullet"`        // marker of unordered items
	Ordered      string   `toml:"ordered"`       // marker of ordered items, %d is the counter
	ListGap      int      `toml:"list_gap"`      // blank lines between items
	CodeIndent   int      `toml:"code_indent"`   // extra columns for code blocks
	QuoteIndent  int      `toml:"quote_indent"`  // extra columns for block quotes
	QuotePrefix  string   `toml:"quote_prefix"`  // written before each quoted line
	Strong       string   `toml:"strong"`        // upper, star or none
	Emph         string   `toml:"emph"`          // underscore or none
	Links        string   `toml:"links"`         // text or url, url appends the destination
	Rule         string   `toml:"rule"`          // fill character of thematic breaks
	Admonitions  []string `toml:"admonitions"`   // div classes written as "NAME:" above an indented body
	NotesTitle   string   `toml:"notes_title"`   // heading above footnotes
	Abbreviation []string `toml:"abbreviations"` // words whose period does not end a sentence
}

// Sync pairs a set of names written in the spec with the same names written
// in code, so drift in either direction is reported
type Sync struct {
	Name   string   `toml:"name"`
	Spec   string   `toml:"spec"`   // regexp run on each spec line, group 1 is the name
	Code   []Finder `toml:"code"`   // places the names must also appear in
	Ignore []string `toml:"ignore"` // names allowed on one side only
	Need   string   `toml:"need"`   // code, spec or both: which side must contain every name of the other
}

// Finder selects code files and the regexp that finds names in them
type Finder struct {
	Glob  string `toml:"glob"`
	Regex string `toml:"regex"`
}

type Checks struct {
	Width   int    `toml:"width"`   // longest allowed rendered or source line, 0 disables
	Unused  bool   `toml:"unused"`  // warn about labels nothing cites
	Heading string `toml:"heading"` // regexp of a numbered heading in a text spec, group 1 is the number
	Syncs   []Sync `toml:"sync"`
}

type Config struct {
	Text  Text   `toml:"text"`
	Check Checks `toml:"check"`
}

func Default() Config {
	return Config{
		Text: Text{
			Width: 72, Indent: 2, Banner: "=",
			LabelFormat: "Sect.  %s", TitleSep: " -- ", UpperTop: true,
			NumberGap: 2, SentenceGap: 2,
			Bullet: "-  ", Ordered: "%d.  ", ListGap: 1,
			CodeIndent: 2, QuoteIndent: 2,
			Strong: "upper", Emph: "underscore", Links: "text", Rule: "-",
			Admonitions:  []string{"note", "warning", "example", "examples"},
			NotesTitle:   "NOTES",
			Abbreviation: []string{"e.g.", "i.e.", "etc.", "vs.", "cf.", "approx.", "no.", "sect."},
		},
		Check: Checks{
			Width:   72,
			Heading: `^\s{0,8}(\d+(?:\.\d+)*[a-z]?)\.?\s{1,3}\S`,
		},
	}
}

// LoadConfig reads a TOML file over the defaults, so a file only has to
// name what it changes
func LoadConfig(path string) (Config, error) {
	c := Default()
	if path == "" {
		return c, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := toml.Unmarshal(raw, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	return c, c.validate()
}

func (c Config) validate() error {
	t := c.Text
	switch {
	case t.Width < 20:
		return fmt.Errorf("text.width %d is too narrow", t.Width)
	case t.Indent < 0 || t.NumberGap < 1:
		return fmt.Errorf("text.indent and text.number_gap must be positive")
	case !oneOf(t.Strong, "upper", "star", "none"):
		return fmt.Errorf("text.strong %q is not upper, star or none", t.Strong)
	case !oneOf(t.Emph, "underscore", "none"):
		return fmt.Errorf("text.emph %q is not underscore or none", t.Emph)
	case !oneOf(t.Links, "text", "url"):
		return fmt.Errorf("text.links %q is not text or url", t.Links)
	case !strings.Contains(t.LabelFormat, "%s"):
		return fmt.Errorf("text.label_format needs a %%s")
	}
	return nil
}

func oneOf(s string, set ...string) bool {
	for _, v := range set {
		if s == v {
			return true
		}
	}
	return false
}

// Set applies one key=value override, named like the toml keys of [text]
func (c *Config) Set(key, val string) error {
	t := &c.Text
	num := func(dst *int) error {
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("%s: %q is not a number", key, val)
		}
		*dst = n
		return nil
	}
	flag := func(dst *bool) error {
		b, err := strconv.ParseBool(val)
		if err != nil {
			return fmt.Errorf("%s: %q is not a bool", key, val)
		}
		*dst = b
		return nil
	}
	var err error
	switch key {
	case "width":
		err = num(&t.Width)
	case "indent":
		err = num(&t.Indent)
	case "number_gap":
		err = num(&t.NumberGap)
	case "sentence_gap":
		err = num(&t.SentenceGap)
	case "list_gap":
		err = num(&t.ListGap)
	case "code_indent":
		err = num(&t.CodeIndent)
	case "quote_indent":
		err = num(&t.QuoteIndent)
	case "upper_top":
		err = flag(&t.UpperTop)
	case "banner":
		t.Banner = val
	case "label_format":
		t.LabelFormat = val
	case "title_sep":
		t.TitleSep = val
	case "bullet":
		t.Bullet = val
	case "ordered":
		t.Ordered = val
	case "quote_prefix":
		t.QuotePrefix = val
	case "strong":
		t.Strong = val
	case "emph":
		t.Emph = val
	case "links":
		t.Links = val
	case "rule":
		t.Rule = val
	case "notes_title":
		t.NotesTitle = val
	default:
		return fmt.Errorf("unknown setting %q", key)
	}
	if err != nil {
		return err
	}
	return c.validate()
}
