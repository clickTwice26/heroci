package cli

import (
	"context"
	"strings"
	"testing"
)

func TestReferencePage(t *testing.T) {
	app := &App{Version: "test"}
	page := app.ReferencePage(context.Background())
	if page.Slug != "cli-reference" || page.Title != "CLI reference" {
		t.Fatalf("page = %+v", page)
	}
	for _, c := range app.commands() {
		if !strings.Contains(page.Markdown, "## hero "+c.name) {
			t.Errorf("%s missing", c.name)
		}
	}
	for _, want := range []string{"-limit int", "how many deploys to list", "-config string"} {
		if !strings.Contains(page.Markdown, want) {
			t.Errorf("reference lacks %q", want)
		}
	}
	if strings.Contains(page.Markdown, "Usage of") {
		t.Error("the flag package's header leaked in")
	}
}
