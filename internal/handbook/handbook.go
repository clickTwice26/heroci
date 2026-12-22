package handbook

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// Page is one documentation page.
type Page struct {
	Slug     string `json:"slug"`  // "deploy", "errors"; the URL is /docs/<slug>
	Title    string `json:"title"` // from the first "# " line
	Markdown string `json:"-"`
}

// Book is every page, in reading order.
type Book struct {
	pages []Page
}

// order puts the pages a newcomer needs first; others follow by name.
var order = []string{"server", "cli", "pipeline", "build-agents", "secrets", "oidc", "deploy", "github", "notifications", "dashboard", "migrate", "backup", "upgrade", "agents", "cli-reference", "errors"}

// Load reads every *.md page of fsys and adds extra pages (generated from
// the code). A page without a "# Title" first line is an error, so a
// broken page is caught by tests, not by readers.
func Load(fsys fs.FS, extra ...Page) (*Book, error) {
	names, err := fs.Glob(fsys, "*.md")
	if err != nil {
		return nil, err
	}
	pages := slices.Clone(extra)
	for _, name := range names {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		p, err := NewPage(strings.TrimSuffix(path.Base(name), ".md"), string(data))
		if err != nil {
			return nil, err
		}
		pages = append(pages, p)
	}
	slices.SortStableFunc(pages, func(a, b Page) int {
		if ra, rb := rank(a.Slug), rank(b.Slug); ra != rb {
			return ra - rb
		}
		return strings.Compare(a.Slug, b.Slug)
	})
	return &Book{pages: pages}, nil
}

// NewPage makes a page from Markdown whose first line is "# Title".
func NewPage(slug, markdown string) (Page, error) {
	first, _, _ := strings.Cut(markdown, "\n")
	title, ok := strings.CutPrefix(first, "# ")
	if !ok || strings.TrimSpace(title) == "" {
		return Page{}, fmt.Errorf("docs page %s: the first line must be \"# Title\"", slug)
	}
	return Page{Slug: slug, Title: strings.TrimSpace(title), Markdown: markdown}, nil
}

func rank(slug string) int {
	if i := slices.Index(order, slug); i >= 0 {
		return i
	}
	return len(order)
}

// Pages returns every page, in reading order.
func (b *Book) Pages() []Page { return slices.Clone(b.pages) }

// Page returns one page by slug.
func (b *Book) Page(slug string) (Page, bool) {
	i := slices.IndexFunc(b.pages, func(p Page) bool { return p.Slug == slug })
	if i < 0 {
		return Page{}, false
	}
	return b.pages[i], true
}
