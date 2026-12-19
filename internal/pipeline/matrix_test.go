package pipeline

import (
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

func TestExpand(t *testing.T) {
	both := map[string][]string{"os": {"linux", "mac"}, "go": {"1.26", "1.27"}}
	tests := []struct {
		name   string
		matrix config.Matrix
		want   []string // labels
	}{
		{"no matrix", config.Matrix{}, []string{""}},
		{"one key", config.Matrix{Values: map[string][]string{"go": {"1.26", "1.27"}}}, []string{"go=1.26", "go=1.27"}},
		{
			"two keys, sorted by key, values in written order",
			config.Matrix{Values: map[string][]string{"os": {"mac", "linux"}, "go": {"1.27", "1.26"}}},
			[]string{"go=1.27,os=mac", "go=1.27,os=linux", "go=1.26,os=mac", "go=1.26,os=linux"},
		},
		{
			"exclude drops every combination with all its values",
			config.Matrix{Values: both, Exclude: []map[string]string{{"os": "mac", "go": "1.26"}, {"os": "windows"}}},
			[]string{"go=1.26,os=linux", "go=1.27,os=linux", "go=1.27,os=mac"},
		},
		{
			"include adds a key where it fits, or a new combination",
			config.Matrix{Values: both, Include: []map[string]string{
				{"go": "1.27", "experimental": "yes"}, // added to both go=1.27 combinations
				{"os": "windows", "go": "1.27"},       // contradicts all: its own combination
				{"os": "windows", "go": "1.27"},       // the same again: not twice
			}},
			[]string{"go=1.26,os=linux", "go=1.26,os=mac", "experimental=yes,go=1.27,os=linux", "experimental=yes,go=1.27,os=mac", "go=1.27,os=windows"},
		},
		{
			"a later include may change what an earlier one added",
			config.Matrix{Values: map[string][]string{"go": {"1.26"}}, Include: []map[string]string{{"cc": "gcc"}, {"cc": "clang"}}},
			[]string{"cc=clang,go=1.26"},
		},
		{
			"only include",
			config.Matrix{Include: []map[string]string{{"os": "linux"}, {"os": "mac", "arch": "arm64"}}},
			[]string{"os=linux", "arch=arm64,os=mac"},
		},
		{
			"exclude everything",
			config.Matrix{Values: map[string][]string{"go": {"1.26"}}, Exclude: []map[string]string{{"go": "1.26"}}},
			nil,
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

func TestStepOutputEnv(t *testing.T) {
	if got := StepOutputEnv("set-up", "cache-hit.x"); got != "HERO_STEPS_SET_UP_CACHE_HIT_X" {
		t.Errorf("StepOutputEnv = %s", got)
	}
}
