package migrate

import (
	"slices"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
	"gopkg.in/yaml.v3"
)

func TestConvertMarketplaceActions(t *testing.T) {
	r := convert(t, "ci.yml", `on: [push, workflow_dispatch]
env:
  NPM_TOKEN: ${{ secrets.NPM_TOKEN }}
jobs:
  build:
    strategy:
      matrix: { node: ["20", "22"] }
    steps:
      - id: lint
        uses: golangci/golangci-lint-action@v6
        with:
          version: ${{ matrix.node }}
          github-token: ${{ secrets.GITHUB_TOKEN }}
          api-key: ${{ secrets.LINT_KEY }}
          level: ${{ github.event.inputs.log-level }}
          flavor: ${{ vars.FLAVOR }}
        env: { FOO: bar }
      - uses: docker://alpine:3@sha256:abc
      - name: pinned
        uses: acme/tool@0123456789abcdef0123456789abcdef01234567
        if: steps.lint.outputs.found == 'true'
      - id: "bad id!"
        uses: acme/other@v1
      - run: echo "${{ steps.lint.outputs.found }}"
`)
	job := r.File.Jobs["build"]
	lint := job.Steps[0]
	if lint.Uses != "golangci/golangci-lint-action@v6" || lint.ID != "lint" || lint.With["version"] != "${{ matrix.node }}" ||
		lint.With["level"] != "${{ inputs.log_level }}" || lint.Env["FOO"] != "bar" || lint.Env["NPM_TOKEN"] != "${{ secrets.NPM_TOKEN }}" {
		t.Errorf("lint step = %+v", lint)
	}
	if _, ok := lint.With["github-token"]; ok {
		t.Errorf("github-token was kept: %v", lint.With)
	}
	if !slices.Contains(job.Secrets, "LINT_KEY") || !slices.Contains(job.Secrets, "NPM_TOKEN") {
		t.Errorf("secrets = %v", job.Secrets)
	}
	if job.Steps[2].If != "steps.lint.outputs.found == 'true'" || job.Steps[3].ID != "" ||
		!strings.Contains(job.Steps[4].Run, "${HERO_STEPS_LINT_FOUND}") {
		t.Errorf("steps = %+v %+v %+v", job.Steps[2], job.Steps[3], job.Steps[4])
	}
	if it := item(t, r, Converted, "ci.yml jobs.build steps[0]"); !strings.Contains(it.Why, "pin it to a commit SHA") {
		t.Errorf("item = %+v", it)
	}
	if it := item(t, r, Converted, "ci.yml jobs.build steps[2]"); strings.Contains(it.Why, "pin") {
		t.Errorf("a pinned action: %+v", it)
	}
	item(t, r, Mapped, "ci.yml jobs.build steps[0] with.github-token")
	item(t, r, Manual, "ci.yml jobs.build steps[0] with.flavor")
	item(t, r, Manual, "ci.yml jobs.build steps[3] id")

	r = convert(t, "ci.yml", "on: push\njobs:\n  a:\n    steps:\n      - uses: actions/setup-go@v5\n        with: {go-version: '1.26'}\n      - uses: acme/x@v1\n")
	item(t, r, Mapped, "ci.yml jobs.a steps[1] container")

	data, err := yaml.Marshal(r.File)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Parse(data); err != nil {
		t.Errorf("the hero.yml is invalid: %v\n%s", err, data)
	}
}

func TestConvertIDTokenPermission(t *testing.T) {
	r := convert(t, "ci.yml", `on: push
permissions: { id-token: write, contents: read }
jobs:
  deploy:
    steps: [{run: ./deploy.sh}]
  lint:
    permissions: read-all
    steps: [{run: make lint}]
`, "release.yml", `on: push
permissions: write-all
jobs:
  publish:
    steps: [{run: ./publish.sh}]
`, "plain.yml", "on: push\njobs:\n  build:\n    steps: [{run: make}]\n")
	for job, want := range map[string]bool{"deploy": true, "lint": false, "publish": true, "build": false} {
		if got := r.File.Jobs[job].IDToken; got != want {
			t.Errorf("%s: id_token = %v", job, got)
		}
	}
	item(t, r, Mapped, "ci.yml jobs.deploy id_token")
}
