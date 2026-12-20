package migrate

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
)

// convert parses and converts workflows given as name, content pairs.
func convert(t *testing.T, files ...string) *Result {
	t.Helper()
	var workflows []*Workflow
	for i := 0; i+1 < len(files); i += 2 {
		w, err := Parse(files[i], []byte(files[i+1]))
		if err != nil {
			t.Fatal(err)
		}
		workflows = append(workflows, w)
	}
	res, err := Convert(workflows)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// item finds the report item about where, or fails.
func item(t *testing.T, r *Result, kind Kind, where string) Item {
	t.Helper()
	for _, it := range r.Report.Items {
		if it.Kind == kind && it.Where == where {
			return it
		}
	}
	t.Fatalf("no %s item at %q in:\n%s", kind, where, reportText(r))
	return Item{}
}

func reportText(r *Result) string {
	var b strings.Builder
	_ = r.Report.WriteText(&b)
	return b.String()
}

func TestConvertSimpleWorkflow(t *testing.T) {
	r := convert(t, "ci.yml", `name: CI
on:
  push: { branches: [main] }
  pull_request:
  workflow_dispatch:
    inputs:
      full: { type: boolean, default: false }
env: { GOFLAGS: -mod=readonly }
concurrency: { group: "ci-${{ github.ref }}", cancel-in-progress: true }
jobs:
  test:
    runs-on: ubuntu-latest
    timeout-minutes: 20
    env:
      NPM_TOKEN: ${{ secrets.NPM_TOKEN }}
      VERSION: v-${{ github.sha }}
    steps:
      - name: Test
        run: go test ./...
        continue-on-error: true
      - run: echo "built $GITHUB_SHA"
        if: github.ref == 'refs/heads/main'
  release:
    needs: test
    if: contains(github.ref, 'release')
    steps:
      - run: ./release.sh
`)
	f := r.File
	if f.On.Push == nil || !slices.Equal(f.On.Push.Branches, []string{"main"}) || f.On.PullRequest == nil {
		t.Errorf("on = %+v", f.On)
	}
	if in := f.On.Manual.Inputs["full"]; in == nil || !slices.Equal(in.Options, []string{"true", "false"}) || in.Default != "false" {
		t.Errorf("input = %+v", in)
	}
	if f.Env["GOFLAGS"] != "-mod=readonly" || f.Concurrency == nil || f.Concurrency.Group != "ci-${branch}" || !f.Concurrency.CancelInProgress {
		t.Errorf("env %v, concurrency %+v", f.Env, f.Concurrency)
	}
	test := f.Jobs["test"]
	if !slices.Equal(test.RunsOn, []string{"linux"}) || time.Duration(test.Timeout) != 20*time.Minute || !slices.Equal(test.Secrets, []string{"NPM_TOKEN"}) {
		t.Errorf("test = %+v", test)
	}
	if s := test.Steps[0]; s.Name != "Test" || !s.AllowFailure || s.Run != "export VERSION=\"v-${HERO_SHA}\"\ngo test ./..." {
		t.Errorf("step 0 = %+v", s)
	}
	if s := test.Steps[1]; s.If != "branch == 'main'" || !strings.Contains(s.Run, `built $HERO_SHA`) {
		t.Errorf("step 1 = %+v", s)
	}
	release := f.Jobs["release"]
	if release.If != "false" || !slices.Equal(release.Needs, []string{"test"}) {
		t.Errorf("release = %+v", release)
	}
	if it := item(t, r, Manual, "ci.yml jobs.release if"); !strings.Contains(it.Why, "contains") || it.Doc != docExpressions {
		t.Errorf("release item = %+v", it)
	}
	item(t, r, Mapped, "ci.yml jobs.test runs-on")
	item(t, r, Mapped, "ci.yml jobs.test env.NPM_TOKEN")
	item(t, r, Converted, "ci.yml on.push")
	if !strings.Contains(string(r.YAML), "on:\n") {
		t.Errorf("YAML:\n%s", r.YAML)
	}
}

func TestConvertKeepsGapsVisible(t *testing.T) {
	r := convert(t, "ci.yml", `on: [push]
jobs:
  build:
    runs-on: [self-hosted, gpu]
    outputs: { v: "${{ steps.v.outputs.v }}", version: "${{ steps.v.outputs.v }}", sha: "${{ github.sha }}" }
    environment: production
    steps:
      - uses: actions/download-artifact@v4
      - id: v
        run: echo "v=1" >> "$GITHUB_OUTPUT"
      - run: echo ${{ runner.os }}
      - shell: pwsh
        run: Write-Host hi
  reuse:
    uses: org/repo/.github/workflows/x.yml@main
`)
	build := r.File.Jobs["build"]
	if !slices.Equal(build.RunsOn, []string{"gpu"}) {
		t.Errorf("runs_on = %v", build.RunsOn)
	}
	if s := build.Steps[0]; !strings.HasPrefix(s.Name, "TODO") || !strings.Contains(s.Run, "exit 1") {
		t.Errorf("action placeholder = %+v", s)
	}
	if s := r.File.Jobs["reuse"].Steps[0]; !strings.Contains(s.Name, "org/repo") {
		t.Errorf("reusable placeholder = %+v", s)
	}
	for _, where := range []string{
		"ci.yml jobs.build outputs.sha", "ci.yml jobs.build environment", "ci.yml jobs.build steps[0]",
		"ci.yml jobs.build steps[2] run", "ci.yml jobs.build steps[3] shell", "ci.yml jobs.reuse uses",
	} {
		item(t, r, Manual, where)
	}
	item(t, r, Converted, "ci.yml jobs.build outputs.v")
	item(t, r, Converted, "ci.yml jobs.build outputs.version")
	if s := build.Steps[1]; !strings.Contains(s.Run, `"$HERO_OUTPUT"`) || s.ID != "v" {
		t.Errorf("output step = %+v", s)
	}
	if last := build.Steps[len(build.Steps)-1]; last.Name != "job outputs" || !strings.Contains(last.Run, `version "$HERO_STEPS_V_V"`) {
		t.Errorf("last step = %+v", last)
	}
}

func TestConvertWrapsBashScripts(t *testing.T) {
	r := convert(t, "ci.yml", `on: push
jobs:
  a:
    steps:
      - run: "[[ -n $X ]] && echo it's set"
      - run: set -o pipefail; make | tee log
        shell: bash
      - run: echo plain
`)
	steps := r.File.Jobs["a"].Steps
	if steps[0].Run != `bash -e -c '[[ -n $X ]] && echo it'\''s set'` {
		t.Errorf("step 0: %s", steps[0].Run)
	}
	if !strings.HasPrefix(steps[1].Run, "bash -eo pipefail -c ") || steps[2].Run != "echo plain" {
		t.Errorf("steps: %q %q", steps[1].Run, steps[2].Run)
	}
}

func TestConvertReportsUnknownKeys(t *testing.T) {
	r := convert(t, "ci.yml", "on: push\nfuture-key: 1\njobs:\n  a:\n    new-thing: x\n    steps:\n      - run: make\n        sparkle: true\n")
	for _, where := range []string{"ci.yml future-key", "ci.yml jobs.a new-thing", "ci.yml jobs.a steps[0] sparkle"} {
		item(t, r, Manual, where)
	}
}

func TestConvertOutputIsValid(t *testing.T) {
	r := convert(t, "ci.yml", ciWorkflow)
	if _, err := config.Parse(r.YAML); err != nil {
		t.Fatalf("%v\n%s", err, r.YAML)
	}
}

func TestConvertMatrixContainerAndServices(t *testing.T) {
	r := convert(t, "ci.yml", `on: push
jobs:
  test:
    strategy:
      fail-fast: false
      matrix:
        go: ["1.26", "1.27"]
        os: [linux]
        include: [{go: "1.25", os: linux}]
        exclude: [{go: "1.26"}, {arch: arm64}]
    container:
      image: golang:${{ matrix.go }}
      env: { CGO_ENABLED: "0" }
      options: --cpus 2
    services:
      db:
        image: postgres:17
        env: { POSTGRES_PASSWORD: test }
        ports: ["5432:5432"]
        options: >-
          --health-cmd "pg_isready -U postgres"
          --health-interval 10s
    steps:
      - run: go test ./...
`)
	job := r.File.Jobs["test"]
	if !slices.Equal(job.Matrix.Values["go"], []string{"1.26", "1.27"}) || len(job.Matrix.Values) != 2 {
		t.Errorf("matrix = %v", job.Matrix)
	}
	if job.Container == nil || job.Container.Image != "golang:${HERO_MATRIX_GO}" || job.Env["CGO_ENABLED"] != "0" {
		t.Errorf("container %+v, env %v", job.Container, job.Env)
	}
	db := job.Services["db"]
	if db == nil || !slices.Equal(db.Ports, []int{5432}) || db.Health != "pg_isready -U postgres" || db.Env["POSTGRES_PASSWORD"] != "test" {
		t.Errorf("db = %+v", db)
	}
	if len(job.Matrix.Include) != 1 || job.Matrix.Include[0]["go"] != "1.25" || len(job.Matrix.Exclude) != 1 {
		t.Errorf("include %v, exclude %v", job.Matrix.Include, job.Matrix.Exclude)
	}
	item(t, r, Converted, "ci.yml jobs.test strategy.matrix.include")
	item(t, r, Manual, "ci.yml jobs.test strategy.matrix.exclude")
	item(t, r, Manual, "ci.yml jobs.test container.options")
	item(t, r, Mapped, "ci.yml jobs.test strategy.fail-fast")
	if it := item(t, r, Mapped, "ci.yml jobs.test services.db"); !strings.Contains(it.Why, "$HERO_SERVICE_DB_HOST") {
		t.Errorf("db item = %+v", it)
	}
	if it := item(t, r, Mapped, "ci.yml jobs.test services.db.options"); it.What != "not kept: --health-interval 10s" {
		t.Errorf("options item = %+v", it)
	}
}

func TestConvertDropsNeedsGitHubWouldRefuse(t *testing.T) {
	r := convert(t, "ci.yml", `on: push
jobs:
  a: { needs: [a, nope], steps: [{run: make}] }
  b: { needs: [c, c], steps: [{run: make}] }
  c: { needs: [b], steps: [{run: make}] }
`)
	jobs := r.File.Jobs
	if len(jobs["a"].Needs) != 0 || len(jobs["b"].Needs)+len(jobs["c"].Needs) != 1 {
		t.Errorf("needs: a %v, b %v, c %v", jobs["a"].Needs, jobs["b"].Needs, jobs["c"].Needs)
	}
	item(t, r, Manual, "ci.yml jobs.a needs")
}

func TestConvertMatrixEntriesWithExpressions(t *testing.T) {
	r := convert(t, "ci.yml", `on: push
jobs:
  test:
    strategy:
      matrix:
        os: [linux]
        include: [{os: "${{ inputs.os }}"}]
    steps: [{run: make}]
`)
	if job := r.File.Jobs["test"]; job.Matrix.Include != nil {
		t.Errorf("include = %v", job.Matrix.Include)
	}
	item(t, r, Manual, "ci.yml jobs.test strategy.matrix.include")
}

// No machine has the windows label: such a job must not look converted,
// nor run on Linux.
func TestConvertWindowsRunner(t *testing.T) {
	r := convert(t, "ci.yml", "on: [push]\njobs:\n  test:\n    runs-on: windows-latest\n    steps: [{run: make}]\n")
	if it := item(t, r, Manual, "ci.yml jobs.test runs-on"); !strings.Contains(it.Why, "Linux and macOS only") {
		t.Errorf("runs-on item = %+v", it)
	}
	if got := r.File.Jobs["test"].RunsOn; !slices.Equal(got, []string{"windows"}) {
		t.Errorf("runs_on = %v", got)
	}
}
