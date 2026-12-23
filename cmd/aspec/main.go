// aspec turns Djot into a plain text specification laid out like the WIRE
// spec, and checks a spec, in either form, against itself and its code
package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nein-ar/dejot/aspec"
	"github.com/nein-ar/dejot/params"
	"github.com/nein-ar/dejot/render/html"
	"github.com/pelletier/go-toml/v2"
	"github.com/urfave/cli/v3"
)

var common = []cli.Flag{
	&cli.StringFlag{Name: "config", Aliases: []string{"c"}, Usage: "aspec.toml, defaults to ./aspec.toml when present"},
	&cli.StringSliceFlag{Name: "set", Aliases: []string{"s"}, Usage: "override a [text] key, as key=value"},
}

func main() {
	cmd := &cli.Command{
		Name:  "aspec",
		Usage: "render and check specifications",
		Commands: []*cli.Command{
			{
				Name: "render", Usage: "render a Djot spec", ArgsUsage: "FILE",
				Flags: append([]cli.Flag{
					&cli.StringFlag{Name: "output", Aliases: []string{"o"}, Usage: "write here instead of stdout"},
					&cli.StringFlag{Name: "format", Aliases: []string{"f"}, Value: "txt", Usage: "txt, html or djot"},
				}, common...),
				Action: render,
			},
			{
				Name: "check", Usage: "validate a spec and keep it in sync with code", ArgsUsage: "FILE",
				Flags: append([]cli.Flag{
					&cli.StringFlag{Name: "root", Value: ".", Usage: "directory the code globs of the config are relative to"},
					&cli.StringFlag{Name: "kind", Usage: "djot or txt, guessed from the extension"},
					&cli.BoolFlag{Name: "quiet", Aliases: []string{"q"}, Usage: "hide warnings"},
				}, common...),
				Action: check,
			},
			{
				Name: "labels", Usage: "list section ids and their numbers", ArgsUsage: "FILE",
				Flags: common, Action: labels,
			},
			{
				Name: "expand", Usage: "apply includes and variables only", ArgsUsage: "FILE",
				Action: func(_ context.Context, c *cli.Command) error {
					src, err := aspec.Expand(arg(c))
					if err != nil {
						return err
					}
					text, _ := src.Resolve(nil)
					_, err = os.Stdout.Write(text)
					return err
				},
			},
			{
				Name: "config", Usage: "print the default configuration",
				Action: func(context.Context, *cli.Command) error {
					raw, err := toml.Marshal(aspec.Default())
					fmt.Print(string(raw))
					return err
				},
			},
		},
	}
	if err := cmd.Run(context.Background(), os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "aspec:", err)
		os.Exit(1)
	}
}

func arg(c *cli.Command) string {
	if c.Args().Len() != 1 {
		fmt.Fprintln(os.Stderr, "aspec: exactly one FILE is required")
		os.Exit(2)
	}
	return c.Args().First()
}

func config(c *cli.Command) (aspec.Config, error) {
	path := c.String("config")
	if path == "" {
		if _, err := os.Stat("aspec.toml"); err == nil {
			path = "aspec.toml"
		}
	}
	cfg, err := aspec.LoadConfig(path)
	if err != nil {
		return cfg, err
	}
	for _, kv := range c.StringSlice("set") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return cfg, fmt.Errorf("--set %q is not key=value", kv)
		}
		if err := cfg.Set(k, v); err != nil {
			return cfg, err
		}
	}
	return cfg, nil
}

func render(_ context.Context, c *cli.Command) error {
	cfg, err := config(c)
	if err != nil {
		return err
	}
	doc, err := aspec.Build(arg(c), cfg)
	if err != nil {
		return err
	}
	if len(doc.Missing) > 0 {
		for _, m := range doc.Missing {
			fmt.Fprintf(os.Stderr, "%s: undefined reference %s\n", m.At, m.Name)
		}
		return fmt.Errorf("%d undefined references", len(doc.Missing))
	}

	var out string
	switch f := c.String("format"); f {
	case "txt":
		out = aspec.RenderText(doc)
	case "djot":
		out = string(doc.Text)
	case "html":
		var buf bytes.Buffer
		if err := html.NewHTMLRenderer(doc.AST, params.Params{}).Render(&buf); err != nil {
			return err
		}
		out = buf.String()
	default:
		return fmt.Errorf("unknown format %q", f)
	}

	if o := c.String("output"); o != "" {
		return os.WriteFile(o, []byte(out), 0o644)
	}
	_, err = fmt.Print(out)
	return err
}

func check(_ context.Context, c *cli.Command) error {
	cfg, err := config(c)
	if err != nil {
		return err
	}
	path := arg(c)
	kind := c.String("kind")
	if kind == "" {
		kind = map[string]string{".djot": "djot", ".dj": "djot"}[filepath.Ext(path)]
		if kind == "" {
			kind = "txt"
		}
	}

	var issues []aspec.Issue
	if kind == "djot" {
		doc, err := aspec.Build(path, cfg)
		if err != nil {
			return err
		}
		issues = aspec.Check(doc, c.String("root"))
	} else {
		src, err := aspec.Expand(path)
		if err != nil {
			return err
		}
		issues = aspec.CheckText(src, cfg, c.String("root"))
	}

	shown := 0
	for _, i := range issues {
		if i.Warn && c.Bool("quiet") {
			continue
		}
		fmt.Println(i)
		shown++
	}
	if aspec.Failed(issues) {
		return fmt.Errorf("%d findings", shown)
	}
	return nil
}

func labels(_ context.Context, c *cli.Command) error {
	cfg, err := config(c)
	if err != nil {
		return err
	}
	doc, err := aspec.Build(arg(c), cfg)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(doc.Labels))
	for id := range doc.Labels {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		fmt.Printf("%-48s %s\n", id, doc.Labels[id])
	}
	return nil
}
