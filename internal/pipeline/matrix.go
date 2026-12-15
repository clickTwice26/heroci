package pipeline

import (
	"maps"
	"slices"
	"strings"
)

// Combination is one entry of an expanded matrix, e.g. {"go": "1.26", "os": "linux"}.
type Combination map[string]string

// Expand returns every combination of the matrix values, in a stable order:
// keys sorted by name, values in the order they were written.
// An empty matrix has exactly one, empty, combination.
//
//	{go: [1.26, 1.27], os: [linux]}  →  {go=1.26 os=linux}, {go=1.27 os=linux}
func Expand(matrix map[string][]string) []Combination {
	combos := []Combination{{}}
	for _, key := range slices.Sorted(maps.Keys(matrix)) {
		var next []Combination
		for _, combo := range combos {
			for _, value := range matrix[key] {
				c := maps.Clone(combo)
				c[key] = value
				next = append(next, c)
			}
		}
		combos = next
	}
	return combos
}

// Label is a short, readable form used in job IDs: "go=1.26,os=linux".
func (c Combination) Label() string {
	parts := make([]string, 0, len(c))
	for _, key := range slices.Sorted(maps.Keys(c)) {
		parts = append(parts, key+"="+c[key])
	}
	return strings.Join(parts, ",")
}

// EnvName is the environment variable a matrix key is exposed as:
// "go-version" becomes "HERO_MATRIX_GO_VERSION".
func EnvName(key string) string {
	return "HERO_MATRIX_" + strings.ToUpper(strings.ReplaceAll(key, "-", "_"))
}
