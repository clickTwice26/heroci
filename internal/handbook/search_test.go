package handbook

import (
	"strings"
	"testing"
)

func testBook(t *testing.T) *Book {
	t.Helper()
	page := func(slug, md string) Page {
		p, err := NewPage(slug, md)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	return &Book{pages: []Page{
		page("deploy", "# Deploys\n\nIntro about releases.\n\n## Health checks\n\nA health check must pass. Health matters.\n\n```\n## not a heading\n```\n"),
		page("server", "# Running the server\n\nThe server receives webhooks.\n\n## When things go wrong\n\nA crash is recovered; the health of runs is kept.\n"),
	}}
}

func TestSearch(t *testing.T) {
	b := testBook(t)
	got := b.Search("health check", 10)
	if len(got) < 2 || got[0].Slug != "deploy" || got[0].Heading != "Health checks" || got[0].Anchor != "health-checks" {
		t.Fatalf("results = %+v", got)
	}
	if !strings.Contains(got[0].Snippet, "health check must pass") {
		t.Errorf("snippet = %q", got[0].Snippet)
	}
	if got := b.Search("webhooks", 10); len(got) != 1 || got[0].Slug != "server" || got[0].Heading != "" {
		t.Errorf("webhooks = %+v", got)
	}
	if got := b.Search("not a heading", 10); len(got) == 0 || got[0].Heading != "Health checks" {
		t.Errorf("a heading inside a code block split the page: %+v", got)
	}
	if got := b.Search("x", 10); got != nil {
		t.Errorf("one-letter query = %+v", got)
	}
	if got := b.Search("health", 1); len(got) != 1 {
		t.Errorf("limit ignored: %d", len(got))
	}
}

func TestAnchor(t *testing.T) {
	for in, want := range map[string]string{
		"Health checks":                   "health-checks",
		"1. Give your SSH account access": "1-give-your-ssh-account-access",
		"`release`: atomic releases":      "release-atomic-releases",
		"HERO-E5001":                      "hero-e5001",
	} {
		if got := Anchor(in); got != want {
			t.Errorf("Anchor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSnippetKeepsUTF8(t *testing.T) {
	text := strings.Repeat("é", 100) + " needle " + strings.Repeat("ü", 100)
	if s := snippet(text, []string{"needle"}); !strings.Contains(s, "needle") || !strings.HasPrefix(s, "…é") {
		t.Errorf("snippet = %q", s)
	}
}

func TestSnippetDropsMarkup(t *testing.T) {
	if s := snippet("| **Freeze.** `hero freeze` |\n```\ncode\n```", []string{"freeze"}); strings.ContainsAny(s, "*`|") {
		t.Errorf("snippet = %q", s)
	}
}
