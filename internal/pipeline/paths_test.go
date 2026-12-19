package pipeline

import (
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

func TestPathsMatch(t *testing.T) {
	tests := []struct {
		paths   []string
		changed []string
		want    bool
	}{
		{nil, nil, true},
		{[]string{"src/**"}, []string{"README.md", "src/a/b.go"}, true},
		{[]string{"src/**"}, []string{"README.md"}, false},
		{[]string{"src/**"}, nil, false},
		{[]string{"src/**", "!src/**/*.md"}, []string{"src/doc/x.md"}, false},
		{[]string{"src/**", "!src/**/*.md"}, []string{"src/doc/x.md", "src/x.go"}, true},
		{[]string{"**", "!docs/**"}, []string{"docs/a.md"}, false},
		{[]string{"**", "!docs/**"}, []string{"docs/a.md", "go.mod"}, true},
		// A later pattern selects the file again.
		{[]string{"**", "!docs/**", "docs/api/**"}, []string{"docs/api/x.md"}, true},
		{[]string{"*.go"}, []string{"cmd/main.go"}, false}, // "*" stays in one directory
	}
	for _, tt := range tests {
		got, reason := PathsMatch(&config.BranchFilter{Paths: tt.paths}, "on.push", tt.changed)
		if got != tt.want || got == (reason != "") {
			t.Errorf("paths %v, changed %v = %v (%s), want %v", tt.paths, tt.changed, got, reason, tt.want)
		}
	}
	if _, reason := PathsMatch(&config.BranchFilter{Paths: []string{"src/**"}}, "on.pull_request", []string{"a"}); !strings.Contains(reason, "on.pull_request.paths") {
		t.Errorf("reason = %q", reason)
	}
}
