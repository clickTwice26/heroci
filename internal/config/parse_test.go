package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
)

const validFile = `
version: 1
on:
  push: { branches: [main] }
env:
  GOFLAGS: -mod=readonly
jobs:
  test:
    matrix:
      go: ["1.26", 1.27]
    timeout: 10m
    steps:
      - name: unit tests
        run: go test ./...
        env: { CGO_ENABLED: "0" }
  build:
    needs: [test]
    steps:
      - run: go build ./...
`

func TestParseValidFile(t *testing.T) {
	f, err := Parse([]byte(validFile))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := f.Jobs["test"].Matrix.Values["go"]; len(got) != 2 || got[1] != "1.27" {
		t.Errorf("matrix values = %v, want [1.26 1.27] as strings", got)
	}
	if got := time.Duration(f.Jobs["test"].Timeout); got != 10*time.Minute {
		t.Errorf("timeout = %v, want 10m", got)
	}
	if got := f.Jobs["build"].Needs; len(got) != 1 || got[0] != "test" {
		t.Errorf("needs = %v", got)
	}
	if f.On.Push == nil || f.On.Push.Branches[0] != "main" {
		t.Errorf("push trigger = %+v", f.On.Push)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name     string
		yaml     string
		wantCode errcode.Code
		wantMsg  string
	}{
		{"empty file", "", errcode.ConfigInvalid, "empty"},
		{"bad yaml", "version: [1", errcode.ConfigSyntax, "invalid YAML"},
		{"unknown key", "version: 1\njobs:\n  a:\n    stepz: []\n", errcode.ConfigInvalid, `unknown key "stepz" in Job`},
		{"bad duration", "version: 1\njobs:\n  a:\n    timeout: soon\n", errcode.ConfigInvalid, `"soon" is not a duration`},
		{"wrong version", "version: 2\njobs:\n  a:\n    steps: [{run: x}]\n", errcode.ConfigVersion, "line 1: version: must be 1"},
		{"no jobs", "version: 1\n", errcode.ConfigInvalid, "at least one job"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.yaml))
			if err == nil {
				t.Fatal("expected an error")
			}
			if code, _ := errcode.Of(err); code != tt.wantCode {
				t.Errorf("code = %s, want %s (error: %v)", code, tt.wantCode, err)
			}
			if !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("error %q does not contain %q", err, tt.wantMsg)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), FileName))
	if code, _ := errcode.Of(err); code != errcode.ConfigNotFound {
		t.Fatalf("code = %s, want %s", code, errcode.ConfigNotFound)
	}
}

func TestLoadReadsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(validFile), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("Load: %v", err)
	}
}

func TestInvalidErrorListsProblems(t *testing.T) {
	_, err := Parse([]byte("version: 3\n"))
	var invalid *InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("expected *InvalidError, got %T", err)
	}
	if len(invalid.Problems) != 2 {
		t.Errorf("got %d problems, want 2: %v", len(invalid.Problems), invalid.Problems)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(validFile))
	f.Add([]byte("version: 1\njobs:\n  a:\n    needs: [a]\n"))
	f.Add([]byte("jobs: [1, 2]"))
	f.Fuzz(func(t *testing.T, data []byte) {
		file, err := Parse(data)
		if err == nil && len(file.Jobs) == 0 {
			t.Fatal("a valid file must have at least one job")
		}
	})
}
