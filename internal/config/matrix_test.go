package config

import (
	"strings"
	"testing"
)

const matrixJob = `version: 1
jobs:
  test:
    matrix:
      os: [linux, mac]
      go: ["1.26", "1.27"]
      exclude: [{os: mac, go: "1.26"}]
      include: [{go: "1.27", experimental: "yes"}]
    steps: [{run: x}]
`

func TestMatrixIncludeExclude(t *testing.T) {
	f, err := Parse([]byte(matrixJob))
	if err != nil {
		t.Fatal(err)
	}
	m := f.Jobs["test"].Matrix
	if len(m.Values) != 2 || len(m.Include) != 1 || m.Include[0]["experimental"] != "yes" || m.Exclude[0]["os"] != "mac" {
		t.Fatalf("matrix = %+v", m)
	}
	out, err := Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "include:") || !strings.Contains(string(out), "exclude:") {
		t.Errorf("marshaled:\n%s", out)
	}
	back, err := Parse(out)
	if err != nil || len(back.Jobs["test"].Matrix.Include) != 1 || len(back.Jobs["test"].Matrix.Values["go"]) != 2 {
		t.Errorf("round trip: %v\n%s", err, out)
	}
}

func TestMatrixRules(t *testing.T) {
	for matrix, want := range map[string]string{
		"{exclude: [{arch: arm}], os: [linux]}": "exclude can only name the matrix's own keys",
		"{include: [{}]}":                       "needs at least one key",
		"{exclude: [{}], os: [a]}":              "needs at least one key",
		"{include: [{'bad key': x}]}":           "matrix key may only use",
		"{os: linux}":                           "wrong type",
		"[linux]":                               "a matrix maps keys",
	} {
		_, err := Parse([]byte("version: 1\njobs:\n  a:\n    matrix: " + matrix + "\n    steps: [{run: x}]\n"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("matrix %s: error = %v, want %q", matrix, err, want)
		}
	}
}
