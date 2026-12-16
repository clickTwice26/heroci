package handbook

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/clickTwice26/heroci/docs"
	"github.com/clickTwice26/heroci/internal/errcode"
)

func TestLoadEmbeddedDocs(t *testing.T) {
	book, err := Load(docs.Files, ErrorsPage())
	if err != nil {
		t.Fatal(err)
	}
	pages := book.Pages()
	if pages[0].Slug != "server" || pages[len(pages)-1].Slug != "errors" {
		t.Errorf("order = %v", slugs(pages))
	}
	deploy, ok := book.Page("deploy")
	if !ok || deploy.Title != "Deploys" || !strings.Contains(deploy.Markdown, "rolled_back") {
		t.Errorf("deploy page = %+v", deploy.Title)
	}
}

func TestErrorsPageListsEveryCode(t *testing.T) {
	page := ErrorsPage()
	for _, info := range errcode.All() {
		if !strings.Contains(page.Markdown, "## "+string(info.Code)) {
			t.Errorf("%s missing", info.Code)
		}
	}
}

func TestLoadRefusesUntitledPage(t *testing.T) {
	fsys := fstest.MapFS{"bad.md": {Data: []byte("no title\n")}}
	if _, err := Load(fsys); err == nil {
		t.Error("untitled page accepted")
	}
}

func slugs(pages []Page) []string {
	var s []string
	for _, p := range pages {
		s = append(s, p.Slug)
	}
	return s
}
