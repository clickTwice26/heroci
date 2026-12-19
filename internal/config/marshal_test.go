package config

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestMarshalRoundTrips(t *testing.T) {
	in := `version: 1
on:
  push:
    branches: [main]
  schedule: ["0 3 * * *"]
env:
  GOFLAGS: -mod=readonly
jobs:
  test:
    matrix:
      go: ["1.26", "1.27"]
    timeout: 1h30m
    container: golang:${HERO_MATRIX_GO}
    steps:
      - run: |
          go vet ./...
          go test ./...
        timeout: 15m
`
	f, err := Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	back, err := Parse(out)
	if err != nil {
		t.Fatalf("Marshal wrote an invalid file: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(f, back) {
		t.Errorf("round trip changed the file:\n%s", out)
	}
	for _, want := range []string{"\non:\n", "timeout: 1h30m\n", "timeout: 15m\n", "container: golang:${HERO_MATRIX_GO}\n", "- \"1.26\"\n"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"allow_failure", "deploy", "needs"} {
		if strings.Contains(string(out), unwanted) {
			t.Errorf("output has empty key %q:\n%s", unwanted, out)
		}
	}
}

func TestDurationMarshal(t *testing.T) {
	for d, want := range map[time.Duration]string{
		90 * time.Second:       "1m30s",
		15 * time.Minute:       "15m",
		time.Hour:              "1h",
		90 * time.Minute:       "1h30m",
		500 * time.Millisecond: "500ms",
	} {
		if got, _ := Duration(d).MarshalYAML(); got != want {
			t.Errorf("%v: got %v, want %s", d, got, want)
		}
	}
}
