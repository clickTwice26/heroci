package pipeline

import (
	"strings"
	"testing"
)

func TestExpand(t *testing.T) {
	tests := []struct {
		name   string
		matrix map[string][]string
		want   []string // labels
	}{
		{"no matrix", nil, []string{""}},
		{"one key", map[string][]string{"go": {"1.26", "1.27"}}, []string{"go=1.26", "go=1.27"}},
		{
			"two keys, sorted by key, values in written order",
			map[string][]string{"os": {"mac", "linux"}, "go": {"1.27", "1.26"}},
			[]string{"go=1.27,os=mac", "go=1.27,os=linux", "go=1.26,os=mac", "go=1.26,os=linux"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, c := range Expand(tt.matrix) {
				got = append(got, c.Label())
			}
			if strings.Join(got, " ") != strings.Join(tt.want, " ") {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEnvName(t *testing.T) {
	if got := EnvName("go-version"); got != "HERO_MATRIX_GO_VERSION" {
		t.Errorf("EnvName = %s", got)
	}
}
