package migrate

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/docs"
	"github.com/clickTwice26/heroci/internal/handbook"
)

func guide(t *testing.T) string {
	t.Helper()
	data, err := fs.ReadFile(docs.Files, "migrate.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestGuideHasEverySectionTheReportLinks keeps the report's links alive.
func TestGuideHasEverySectionTheReportLinks(t *testing.T) {
	anchors := map[string]bool{}
	for _, line := range strings.Split(guide(t), "\n") {
		if heading, ok := strings.CutPrefix(line, "## "); ok {
			anchors[handbook.Anchor(heading)] = true
		}
	}
	for _, link := range docAnchors {
		if _, anchor, _ := strings.Cut(link, "#"); !anchors[anchor] {
			t.Errorf("migrate.md has no section for %s", link)
		}
	}
}

// TestGuideExampleIsWhatMigrateWrites converts the guide's example and
// compares the result with the guide's.
func TestGuideExampleIsWhatMigrateWrites(t *testing.T) {
	_, example, ok := strings.Cut(guide(t), "## Example")
	if !ok {
		t.Fatal("no ## Example section")
	}
	blocks := yamlBlocks(example)
	if len(blocks) != 2 {
		t.Fatalf("want 2 yaml blocks in the example, got %d", len(blocks))
	}
	r := convert(t, "ci.yml", blocks[0])
	if string(r.YAML) != blocks[1] {
		t.Errorf("the guide shows:\n%s\nhero migrate writes:\n%s", blocks[1], r.YAML)
	}
}

func yamlBlocks(markdown string) []string {
	var blocks []string
	for _, part := range strings.Split(markdown, "```yaml\n")[1:] {
		block, _, _ := strings.Cut(part, "```")
		blocks = append(blocks, block)
	}
	return blocks
}
