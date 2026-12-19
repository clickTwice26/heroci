package migrate

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestConvertCommonActions(t *testing.T) {
	r := convert(t, "ci.yml", `on: push
jobs:
  test:
    strategy:
      matrix: { go: ["1.26", "1.27"] }
    steps:
      - uses: actions/checkout@v4
        with: { fetch-depth: 0 }
      - uses: actions/setup-go@v5
        with: { go-version: "${{ matrix.go }}", cache: true }
      - uses: actions/cache@v4
        with:
          path: |
            ~/go/pkg/mod
            node_modules
            ./.tool-cache
          key: ${{ runner.os }}-${{ hashFiles('**/go.sum', 'package-lock.json') }}
          restore-keys: go-
      - run: go test ./...
      - uses: actions/upload-artifact@v4
        if: always()
        with: { name: report, path: report.xml, retention-days: 5 }
      - uses: ./.github/actions/notify
`)
	job := r.File.Jobs["test"]
	if job.Container == nil || job.Container.Image != "golang:${HERO_MATRIX_GO}" {
		t.Errorf("container = %+v", job.Container)
	}
	if len(job.Cache) != 1 || !slices.Equal(job.Cache[0].Key, []string{"**/go.sum", "package-lock.json"}) ||
		!slices.Equal(job.Cache[0].Paths, []string{"node_modules", ".tool-cache"}) {
		t.Errorf("cache = %+v", job.Cache)
	}
	if a := job.Artifacts; a == nil || !slices.Equal(a.Paths, []string{"report.xml"}) || a.When != "always" || time.Duration(a.Retention) != 5*24*time.Hour {
		t.Errorf("artifacts = %+v", a)
	}
	if len(job.Steps) != 2 || job.Steps[0].Run != "go test ./..." || job.Steps[1].Uses != "./.github/actions/notify" {
		t.Errorf("steps = %+v", job.Steps)
	}
	item(t, r, Mapped, "ci.yml jobs.test steps[0]")
	item(t, r, Manual, "ci.yml jobs.test steps[0] with.fetch-depth")
	item(t, r, Mapped, "ci.yml jobs.test steps[1] with.cache")
	item(t, r, Mapped, "ci.yml jobs.test steps[2] with.path")
	item(t, r, Converted, "ci.yml jobs.test steps[5]")
}

func TestConvertSetupActions(t *testing.T) {
	tests := []struct{ uses, with, want string }{
		{"actions/setup-node@v4", "node-version: 20.x", "node:20"},
		{"actions/setup-node@v4", "node-version: lts/*", "node:lts"},
		{"actions/setup-python@v5", "python-version: '3.12'", "python:3.12"},
		{"actions/setup-go@v5", "go-version: stable", "golang:latest"},
		{"ruby/setup-ruby@v1", "ruby-version: '3.3'", "ruby:3.3"},
		{"actions/setup-go@v5", "go-version-file: go.mod", ""},
		{"actions/setup-node@v4", "node-version: '>=18'", ""},
	}
	for _, tt := range tests {
		r := convert(t, "ci.yml", "on: push\njobs:\n  a:\n    steps:\n      - uses: "+tt.uses+"\n        with: { "+tt.with+" }\n      - run: make\n")
		got := ""
		if ct := r.File.Jobs["a"].Container; ct != nil {
			got = ct.Image
		}
		if got != tt.want {
			t.Errorf("%s %s: container %q, want %q", tt.uses, tt.with, got, tt.want)
		}
	}
}

func TestConvertSecondSetupNeedsAPerson(t *testing.T) {
	r := convert(t, "ci.yml", `on: push
jobs:
  a:
    steps:
      - uses: actions/setup-go@v5
        with: { go-version: "1.27" }
      - uses: actions/setup-node@v4
        with: { node-version: "22" }
      - run: make
`)
	if r.File.Jobs["a"].Container.Image != "golang:1.27" {
		t.Errorf("container = %+v", r.File.Jobs["a"].Container)
	}
	if it := item(t, r, Manual, "ci.yml jobs.a steps[1]"); !strings.Contains(it.Why, "golang:1.27") {
		t.Errorf("item = %+v", it)
	}
}

func TestConvertArtifactPatternsNeedAPerson(t *testing.T) {
	r := convert(t, "ci.yml", "on: push\njobs:\n  a:\n    steps:\n      - run: make\n      - uses: actions/upload-artifact@v4\n        with: { path: 'dist/*.tar.gz' }\n")
	if r.File.Jobs["a"].Artifacts != nil {
		t.Errorf("artifacts = %+v", r.File.Jobs["a"].Artifacts)
	}
	item(t, r, Manual, "ci.yml jobs.a steps[1] with.path")
	item(t, r, Manual, "ci.yml jobs.a steps[1]")
}
