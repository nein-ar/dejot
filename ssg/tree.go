package ssg

import (
	"path"
	"sort"
	"strconv"
	"strings"
)

const indexHTML = "index.html"

// buildTree links pages to the nearest ancestor by output path and orders
// them. It returns the pages without duplicates of one path.
func (s *Site) buildTree(in []*Page) []*Page {
	pages := make([]*Page, 0, len(in))
	byPath := make(map[string]*Page, len(in))
	s.Home = nil
	for _, p := range in {
		p.Parent, p.Section, p.Children, p.Pages = nil, nil, nil, nil
		p.site = s
		if p.Path == "" {
			p.Path = pathFromRel(p.RelPath, s.Config)
		}
		if p.URL == "" {
			p.URL = urlFromPath(p.Path)
		}
		p.RelURL = s.relURL(p.URL)
		if _, seen := byPath[p.Path]; seen {
			continue
		}
		byPath[p.Path] = p
		pages = append(pages, p)
		if p.Kind == KindHome && s.Home == nil {
			s.Home = p
		}
	}

	for _, p := range pages {
		if p == s.Home {
			continue
		}
		if parent := ancestor(p.Path, byPath, s.Home); parent != nil {
			p.Parent = parent
			parent.Children = append(parent.Children, p)
			parent.Pages = append(parent.Pages, p)
		}
	}

	// a page others live under is a list even when its front matter did not
	// declare it
	for _, p := range pages {
		if len(p.Children) > 0 && p.Kind == KindPage {
			p.Kind = KindSection
		}
	}
	for _, p := range pages {
		for up := p.Parent; up != nil; up = up.Parent {
			if up.Kind == KindSection {
				p.Section = up
				break
			}
		}
		sortPages(p.Pages)
		sortPages(p.Children)
	}
	sortPages(pages)
	return pages
}

// ancestor of posts/hello/index.html is posts/index.html, then index.html
func ancestor(p string, byPath map[string]*Page, home *Page) *Page {
	dir := path.Dir(p)
	if path.Base(p) == indexHTML {
		dir = path.Dir(dir)
	}
	for dir != "." && dir != "/" {
		if parent, ok := byPath[path.Join(dir, indexHTML)]; ok {
			return parent
		}
		dir = path.Dir(dir)
	}
	return home
}

// taxonomyPages makes the list of terms of every configured taxonomy and one
// page per term. A content page at the same path keeps its title and text.
func (s *Site) taxonomyPages(pages []*Page) []*Page {
	byPath := make(map[string]*Page, len(pages))
	for _, p := range pages {
		byPath[pathFromRelOr(p, s.Config)] = p
	}
	var made []*Page
	page := func(rel, title, kind string) *Page {
		at := pathFromRel(rel, s.Config)
		if p, ok := byPath[at]; ok {
			p.Kind, p.Terms = kind, nil
			return p
		}
		p := newPage()
		p.Title, p.Kind, p.RelPath, p.Path = title, kind, rel, at
		p.Params["title"] = title
		byPath[at] = p
		made = append(made, p)
		return p
	}

	for _, name := range s.Config.Taxonomies {
		terms := make(map[string]*Term)
		for _, p := range pages {
			for _, value := range stringList(p.Params[name]) {
				slug := urlize(value)
				if slug == "" {
					continue
				}
				t, ok := terms[slug]
				if !ok {
					t = &Term{Name: value}
					terms[slug] = t
				}
				t.Pages = append(t.Pages, p)
			}
		}
		// the site declared it, so its address holds before the first term
		list := page(name, strings.Title(name), KindTaxonomy)
		slugs := make([]string, 0, len(terms))
		for slug := range terms {
			slugs = append(slugs, slug)
		}
		sort.Strings(slugs)
		for _, slug := range slugs {
			t := terms[slug]
			sortPages(t.Pages)
			t.Page = page(path.Join(name, slug), t.Name, KindTerm)
			list.Terms = append(list.Terms, t)
		}
	}
	return made
}

// attachTerms gives a term page the pages that carry its term, which do not
// live below it in the tree
func attachTerms(pages []*Page) {
	for _, p := range pages {
		for _, t := range p.Terms {
			t.Page.Pages = t.Pages
		}
	}
}

func pathFromRelOr(p *Page, cfg *Config) string {
	if p.Path != "" {
		return p.Path
	}
	return pathFromRel(p.RelPath, cfg)
}

func stringList(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			out = append(out, stringValue(item))
		}
		return out
	case string:
		if x == "" {
			return nil
		}
		return []string{x}
	}
	return nil
}

// Paginator is the part of a long list that one output shows
type Paginator struct {
	Pages  []*Page
	Number int
	Total  int
	Prev   string   // URL, empty on the first
	Next   string   // URL, empty on the last
	Links  []string // URL of every part in order, for a numbered pager
}

type paged struct {
	path      string
	paginator *Paginator
}

// paginate returns the outputs of one page: itself, and page/2/ and on when
// its list is longer than the limit
func (s *Site) paginate(p *Page) []paged {
	size := s.Config.Paginate
	if v, ok := p.Params["paginate"]; ok {
		size = intValue(v)
	}
	list := p.Pages
	if p.Kind != KindTerm {
		list = p.RegularPages()
	}
	if !p.isContainer() || size <= 0 || len(list) <= size {
		return []paged{{p.Path, &Paginator{Pages: list, Number: 1, Total: 1}}}
	}

	total := (len(list) + size - 1) / size
	dir := path.Dir(p.Path)
	at := func(n int) string {
		if n == 1 {
			return p.Path
		}
		return path.Join(dir, "page", pathFromRel(strconv.Itoa(n), s.Config))
	}
	links := make([]string, total)
	for i := range links {
		links[i] = s.relURL(urlFromPath(at(i + 1)))
	}
	out := make([]paged, total)
	for i := range out {
		n := i + 1
		pg := &Paginator{Pages: list[i*size : min(n*size, len(list))], Number: n, Total: total, Links: links}
		if n > 1 {
			pg.Prev = links[i-1]
		}
		if n < total {
			pg.Next = links[i+1]
		}
		out[i] = paged{at(n), pg}
	}
	return out
}
