package handbook

import (
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/docs"
)

func TestHTML(t *testing.T) {
	p, _ := NewPage("x", "# Title\n\n## Health `checks`\n\nSee [deploys](deploy.md#rollback), [readme](../README.md) and [site](https://heroci.dev).\n\n| a | b |\n|---|---|\n| 1 | 2 |\n")
	html, err := HTML(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<h2 id="health-checks">`,
		`href="/docs/deploy#rollback"`,
		`href="../README.md"`,
		`href="https://heroci.dev"`,
		`<table>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML lacks %s:\n%s", want, html)
		}
	}
}

func TestHTMLIsSafe(t *testing.T) {
	p, _ := NewPage("x", "# T\n\n<script>alert(1)</script>\n\n[click](javascript:alert(1))\n\n<img src=x onerror=alert(1)>\n")
	html, _ := HTML(p)
	for _, bad := range []string{"<script", "javascript:", "onerror"} {
		if strings.Contains(html, bad) {
			t.Errorf("rendered %q:\n%s", bad, html)
		}
	}
}

func TestEveryPageRenders(t *testing.T) {
	book, err := Load(docs.Files, ErrorsPage())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range book.Pages() {
		if _, err := HTML(p); err != nil {
			t.Errorf("%s: %v", p.Slug, err)
		}
	}
}
