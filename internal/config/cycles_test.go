package config

import (
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
)

func TestCycles(t *testing.T) {
	tests := []struct {
		name    string
		jobs    string
		wantMsg string // empty means valid
	}{
		{"no cycle", "a: []\nb: [a]\nc: [a, b]", ""},
		{"two jobs", "a: [b]\nb: [a]", "a → b → a"},
		{"three jobs", "a: [c]\nb: [a]\nc: [b]", "a → c → b → a"},
		{"cycle next to valid jobs", "ok: []\nx: [ok, y]\ny: [x]", "x → y → x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(pipelineWithNeeds(tt.jobs)))
			if tt.wantMsg == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if code, _ := errcode.Of(err); code != errcode.DependencyCycle {
				t.Errorf("code = %s, want %s (error: %v)", code, errcode.DependencyCycle, err)
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("error %v does not contain %q", err, tt.wantMsg)
			}
		})
	}
}

// pipelineWithNeeds builds a hero.yml from lines like "b: [a]" (job b needs a).
func pipelineWithNeeds(spec string) string {
	var b strings.Builder
	b.WriteString("version: 1\njobs:\n")
	for _, line := range strings.Split(spec, "\n") {
		name, needs, _ := strings.Cut(line, ": ")
		b.WriteString("  " + name + ":\n    needs: " + needs + "\n    steps: [{run: x}]\n")
	}
	return b.String()
}
