# dejot

Djot parser, renderers and `ssg`, a static site generator.

`ssg` works as a library and as the `dejot-ssg` binary. It handles pages,
sections, taxonomies, data, templates, themes and outputs. It has no built in
idea of a blog, a port tree, a manpage or a package site.

## aspec

`aspec` turns Djot into a plain text specification and checks a spec against
itself and the code it describes.

```sh
go build ./cmd/aspec
aspec render -c aspec.toml spec.djot          # text, laid out like the WIRE spec
aspec render -f html spec.djot
aspec check  -c aspec.toml --root . spec.djot # references, ids, outline, width, sync
aspec check  -c aspec.toml --root . spec.txt  # same for a spec kept as laid out text
aspec labels spec.djot                        # section ids and their numbers
aspec config                                  # print the defaults
```

Headings are numbered from the nesting (1, 1.1, 1.1.1). A heading's id is the
slug of its title joined to its parent's id, or an explicit `{#id}` on the
line above it. `%-id-%` anywhere in the text becomes `Sect.  1.2`. A heading
marked `{.unnumbered}` takes no number. `%- include file -%` and
`%-name = "value"-%` work as before, and `%-name-%` prints a variable.

Layout is configured in the `[text]` table, a file only names what it
changes, and `--set key=value` overrides one key from the command line:

```toml
[text]
width = 72          # columns, banners included
indent = 2          # columns per heading level
banner = "="        # level 1 rule, empty for none
label_format = "Sect.  %s"
title_sep = " -- "
sentence_gap = 2    # spaces after a sentence, 1 keeps single spacing
bullet = "-  "
strong = "upper"    # upper, star or none
admonitions = ["note", "warning"]  # ::: note divs become "NOTE:" blocks
```

`[check]` ties the spec to code. Each `[[check.sync]]` names a regexp for the
spec and one or more `[[check.sync.code]]` globs and regexps for code, and
reports a name that is on one side only:

```toml
[[check.sync]]
name = "error codes"
spec = '\bERR code=([A-Z]+)'
need = "code"       # code: spec names must exist in code, spec: the reverse, both
ignore = ["KNOWNGAP"]
  [[check.sync.code]]
  glob = "pkg/**/*.go"
  regex = 'sendErr\("([A-Z]+)"'
```

A spec kept as laid out text, like WIRE, only uses aspec for its macros. For
that form `check` verifies that every `%- id = "Sect.  N" -%` definition
agrees with the heading below it, that numbers run without gaps, that every
reference is defined, and that no line passes the width limit.

## Library

```go
import "github.com/nein-ar/dejot/ssg"

cfg := ssg.NewConfig()
cfg.Title = "Example"
cfg.ContentDir = "content"
cfg.DataDir = "data"
cfg.ThemesDir = "themes"
cfg.Theme = "default"
cfg.OutputDir = "public"
cfg.CacheDir = ".cache"

site, err := ssg.Load(cfg)
if err != nil {
    return err
}
site.AddData("build", map[string]any{"commit": "abc123"})
site.AddOutput("index.json", []byte(`{"ok":true}`))

result, err := site.Build()
if result.Skipped {
    // no Djot was parsed and no template was executed
}
```

`ssg.Render` and `ssg.RenderFile` convert Djot to HTML without a site.

## Binary

```sh
go build ./cmd/dejot-ssg
./dejot-ssg build --config ssg.toml
./dejot-ssg serve --config ssg.toml --addr 127.0.0.1:1313
./dejot-ssg new --config ssg.toml posts/hello
./dejot-ssg render page.djot
```

A program may set `Config.Symbol` to say what `:name:` stands for, such as
emoji. `serve` builds again when a source changes. `new` writes a content file from
`archetypes/<section>.djot`, else `archetypes/default.djot`.

## Configuration

```toml
title = "Example"
base_url = "https://example.org/"
theme = "default"

content_dir = "content"
data_dir = "data"
themes_dir = "themes"
layouts_dir = "layouts"
static_dir = "static"
output_dir = "public"
cache_dir = ".cache"
ugly_urls = false
extensions = [".djot"]
index_file = "_index"

archetypes_dir = "archetypes"

taxonomies = ["tags"]       # front matter lists that get term pages
paginate = 10               # split longer lists, 0 never
footnote_return = "↩︎"       # text of the link back from a footnote
git_info = false            # date pages from their last commit
ignore_files = []           # expressions of content paths to skip
build_drafts = false
build_future = false

allow_commands = false
command_timeout_seconds = 60
command_deps = []

[menus]
main = [ { name = "About", url = "/about/", weight = 1 } ]

[params]
anything = "read from .Site.Params.anything"
```

Keys outside the core list are merged into `[params]`, so a site can keep its
own values at the top level.

## Content

A content file is optional front matter followed by Djot:

```djot
---
title = "Hello"
date = "2026-01-02"
layout = "single"
weight = 10
---

# Hello

This is *Djot*.
```

`---` front matter accepts TOML or YAML. `+++` is TOML. Templates also see front
matter keys as `.Page.Params.<key>`.

Paths map to pretty URLs:

| Source | Output |
| --- | --- |
| `content/_index.djot` | `index.html` |
| `content/about.djot` | `about/index.html` |
| `content/posts/_index.djot` | `posts/index.html` |
| `content/posts/hello.djot` | `posts/hello/index.html` |

Front matter can set `url = "/some/file.html"` for an exact output path, or
`slug` to change the last path part.

Djot includes and variables from `aspec` work in content:

```djot
%- include ../shared/header.djot -%
%-version = "1.2.3"-%
Released %-version-%.
```

## Data

Every `.json`, `.toml` or YAML file under `data_dir` becomes
`.Site.Data.<name>`. Nested directories become nested maps:

```text
data/team/people.json   -> .Site.Data.team.people
```

`site.AddData(name, value)` adds data in code and wins over a file with the same
name. JSON integers become `int`, so templates can compare them with integer
literals.

## Templates

Templates are Go `html/template` files under `layouts/` and
`themes/<theme>/layouts/`. The project `layouts/` directory wins when both have
a file with the same name. A page picks a layout from front matter `layout`,
then `<section>/<kind>`, `<section>/single` or `<section>/list`, then its kind:

- `home`: `home`, `index`, `_default/home`, `_default/index`, `_default/list`
- `section`: `list`, `section`, `_default/list`
- `taxonomy`: `terms`, `_default/terms`, `_default/list`
- `term`: `term`, `_default/term`, `_default/list`
- `page`: `single`, `page`, `_default/single`

If a base exists (`_default/baseof.html` or `_default/base.html`), the layout
renders first. Its result is `.Body` in the base, and what it `define`s
replaces the `block`s of the base. Set `no_base = true` in front matter to skip
the base. Templates under `partials/` and `_markup/` are shared; all others are
layouts and see only their own definitions.

The context contains:

| Field | Meaning |
| --- | --- |
| `.Site` | `Title`, `Description`, `BaseURL`, `Params`, `Data`, `Pages`, `Home`, `Menus` |
| `.Page` | `Title`, `Kind`, `Layout`, `Path`, `URL`, `RelURL`, `Permalink`, `Params`, `Date`, `Updated`, `Content`, `Summary`, `TOC`, `ID`, `Base`, `RegularPages`, `Sections`, `Parent`, `Terms`, `Uses NAME` |
| `.Content` | the page content as safe HTML |
| `.Body` | the rendered layout, used by the base template |
| `.Data` | `.Site.Data` |
| `.Params` | `.Page.Params` |
| `.Pages` | child pages of the current section |
| `.Paginator` | `Pages`, `Number`, `Total`, `Prev`, `Next` of the part of a list being written, and `Links` to every part |

Functions include `dict`, `list`, `default`, string helpers, `href`, `asset`,
`absURL`, `relURL`, `json`, `safeHTML`, `safeURL`, `date`, `formatTime`,
`timeAgo`, `within`, `formatBytes`, `formatDuration`, `plural`, `percent`, `min`,
`max`, `first`, `last`, `reverse`, `sortBy`, `where`, `uniq`, `partial`,
`urlquery`, `urlize`, `errorf`, `exec`, `dep` and `djot`. `.Site` also has
`Sections`, `RegularPages` and `GetPage`.

## Markup templates

A theme renders an element its own way with a template named after it:
`_markup/<kind>.html`, or `_markup/<kind>-<name>.html` for one language of a
code block or one class. The kinds are `codeblock`, `div`, `span`, `link`,
`image`, `symbol` and `heading`. So `_markup/codeblock-mermaid.html` draws
` ```mermaid ` blocks and `_markup/link-preview.html` draws
`[text](url){.preview}`.

The template gets `.Element` (`Text`, `Lang`, `Classes`, `Attrs`, `ID`,
`Level`, `Destination`), `.Inner` (the rendered children), `.Ordinal`, `.Page`
and `.Site`. The page records the name, so a base loads a script only where it
is wanted: `{{ if .Page.Uses "mermaid" }}`. `code` and `math` are recorded too.

`href CURRENT TARGET` makes a root relative link relative to the current output
path. `asset PATH` resolves a site-root path, or joins it to `params.assets_url`
when that is set. `versioned NAME` is the address of a static file with a sum of
its content, for a stylesheet or a script that a cache must not answer with an
old copy. `djot SOURCE` renders a Djot string to safe HTML.

## Commands

Templates can run commands when `allow_commands = true`. The command runs in
the site root with no shell, so it receives arguments as written.

```gotemplate
{{ $table := exec "git" "-C" "ports" "log" "--format=%h %s" (dep "git:ports") }}
{{ djot $table }}
```

`exec` takes a command and arguments. A `dep` value is an input, not an
argument. The cache stores the result under a key built from:

- the command and its arguments
- the templates that call the command, including partials they name
- every declared dependency
- the site root

The cache means an unrelated CSS or content change does not run the command
again. A change to the command, its template closure or a declared dependency
does. Declare literal paths in `dep` so the build fingerprint sees them.
`command_deps` adds dependencies that only exist as runtime strings.

Dependency kinds:

- `file:PATH`: file content
- `dir:PATH`: file names and content below a directory, ignoring dot files and
  `.git`
- `data:NAME`: one data value, or all data when `NAME` is empty
- `git:PATH`: repository `HEAD` and working tree status

`command_timeout_seconds` limits a single command, with 60 seconds as the
default.

## Themes

```text
themes/default/
  theme.toml
  layouts/
  static/
```

A program may carry themes of its own in `Config.Themes`, a map of `fs.FS` by
name. A theme in `themes_dir` wins over a carried one of the same name. A theme
may also hold `archetypes/`.

A theme can extend another theme:

```toml
name = "xplshn"
extends = "base"
```

The child inherits every layout and static file it does not override. Static
files mirror the output root, so a theme that wants `/assets/x.css` puts the
file at `static/assets/x.css`. The generator assumes nothing about that layout.

## Caching

`Build` fingerprints the config, templates, content, data, static files,
command dependencies and queued outputs. When the fingerprint and the output
tree do not change, it returns `Skipped == true` before parsing Djot or running
a template.

When the fingerprint changes, the builder compares each output by content hash,
so it writes only files with different bytes. It deletes outputs that disappear,
along with empty directories. A theme switch leaves no stale files.

`Force` ignores the fingerprint. `DryRun` reports without writing.

## Scripts a page needs

A static file at `static/_use/NAME/path` is written to `path` only when some
page uses `NAME`: the language of a code block or the class a markup template
took, `code`, `math`, or what a template said with `{{ .Page.Use "NAME" }}`.

A program may add template functions in `Config.Funcs`.

## Outputs

A theme asks for a feed, a sitemap or `robots.txt` by having a template named
`rss.xml` (an `index.xml` in every list), `sitemap.xml` or `robots.txt`; these
are `text/template`. A `404` layout makes `404.html`.

A page with `Load` and `Version` set produces its content only when written,
for sites too large to hold in memory.

`site.AddOutput(path, bytes)` and
`site.AddTemplateOutput(path, template, context)` add files that are not pages:
JSON indexes, feeds, generated scripts, sitemaps. They use the same cache and
cleanup as pages and static files.

## Conformance

The files under `tests/` are the upstream `djot.js` functional suite. `go test`
runs both HTML expectations and AST and source position expectations through
`render/asttext`. The test runner skips Lua filter tests because this module has
no Lua runtime.
