package migrate

import (
	"slices"
	"strings"
	"testing"
)

func TestConvertMergesWorkflows(t *testing.T) {
	r := convert(t,
		"ci.yml", `on:
  push: { branches: [main] }
  pull_request:
env: { MODE: ci }
concurrency: ci-${{ github.ref }}
jobs:
  test:
    steps: [{run: make test}]
`,
		"nightly.yml", `on:
  schedule: [{cron: "0 3 * * *"}]
env: { MODE: nightly }
concurrency: nightly
jobs:
  test:
    steps: [{run: make test-all}]
  bench:
    needs: test
    if: github.ref == 'refs/heads/main'
    steps: [{run: make bench}]
`,
		"release.yml", `on:
  push: { branches: [release] }
jobs:
  publish:
    steps: [{run: make publish}]
`)
	f := r.File
	if !slices.Equal(f.On.Push.Branches, []string{"main", "release"}) || f.On.PullRequest == nil || !slices.Equal(f.On.Schedule, []string{"0 3 * * *"}) {
		t.Errorf("on = %+v %+v", f.On, f.On.Push)
	}
	want := map[string]string{
		"ci-test":      "(event == 'push' && (branch == 'main')) || event == 'pull_request'",
		"nightly-test": "event == 'schedule'",
		"bench":        "(event == 'schedule') && (branch == 'main')",
		"publish":      "(event == 'push' && (branch == 'release'))",
	}
	for name, cond := range want {
		job := f.Jobs[name]
		if job == nil || job.If != cond {
			t.Errorf("%s: if = %+v, want %q", name, job, cond)
		}
	}
	if !slices.Equal(f.Jobs["bench"].Needs, []string{"nightly-test"}) {
		t.Errorf("bench needs %v", f.Jobs["bench"].Needs)
	}
	if f.Env != nil || f.Jobs["ci-test"].Env["MODE"] != "ci" || f.Jobs["nightly-test"].Env["MODE"] != "nightly" {
		t.Errorf("env: file %v, jobs %v %v", f.Env, f.Jobs["ci-test"].Env, f.Jobs["nightly-test"].Env)
	}
	if f.Concurrency == nil || f.Concurrency.Group != "ci-${branch}" {
		t.Errorf("concurrency = %+v", f.Concurrency)
	}
	item(t, r, Manual, "nightly.yml concurrency")
	item(t, r, Mapped, "nightly.yml env")
}

func TestConvertMergesSameTriggersWithoutGuards(t *testing.T) {
	r := convert(t,
		"a.yml", "on: [push]\njobs:\n  a:\n    steps: [{run: make a}]\n",
		"b.yml", "on: [push]\njobs:\n  b:\n    steps: [{run: make b}]\n")
	if r.File.Jobs["a"].If != "" || r.File.Jobs["b"].If != "" {
		t.Errorf("guards on identical triggers: %q %q", r.File.Jobs["a"].If, r.File.Jobs["b"].If)
	}
}

func TestConvertReportsBranchPatternsItCannotGuard(t *testing.T) {
	r := convert(t,
		"a.yml", "on:\n  push: { branches: ['release/*'] }\njobs:\n  a:\n    steps: [{run: make a}]\n",
		"b.yml", "on:\n  push: { branches: [main] }\njobs:\n  b:\n    steps: [{run: make b}]\n")
	if got := r.File.Jobs["a"].If; got != "event == 'push'" {
		t.Errorf("a: if = %q", got)
	}
	item(t, r, Manual, "a.yml on.push")
}

func TestConvertTagWorkflows(t *testing.T) {
	r := convert(t,
		"ci.yml", "on: [push]\njobs:\n  test:\n    steps: [{run: make}]\n",
		"release.yml", "on:\n  push: { tags: ['v*'] }\njobs:\n  release:\n    runs-on: ${{ matrix.os }}\n    steps: [{run: make release}]\n")
	if got := r.File.Jobs["release"].If; got != "event == 'tag'" {
		t.Errorf("release: if = %q", got)
	}
	if got := r.File.Jobs["test"].If; got != "event == 'push'" {
		t.Errorf("test: if = %q", got)
	}
	if !slices.Equal(r.File.On.Tag, []string{"v*"}) {
		t.Errorf("on.tag = %v", r.File.On.Tag)
	}
	if r.File.Jobs["release"].RunsOn != nil {
		t.Errorf("runs_on = %v", r.File.Jobs["release"].RunsOn)
	}
	if it := item(t, r, Manual, "release.yml jobs.release runs-on"); !strings.Contains(it.Why, "matrix") {
		t.Errorf("runs-on item = %+v", it)
	}
}

func TestConvertPaths(t *testing.T) {
	r := convert(t, "ci.yml", `on:
  push: { paths: ["src/**", "**.go", "!**_test.go"] }
  pull_request: { paths-ignore: ["docs/**", "**.md"] }
jobs:
  a:
    steps: [{run: make}]
`)
	if got := r.File.On.Push.Paths; !slices.Equal(got, []string{"src/**", "**/*.go", "!**/*_test.go"}) {
		t.Errorf("push paths = %q", got)
	}
	if got := r.File.On.PullRequest.Paths; !slices.Equal(got, []string{"**", "!docs/**", "!**/*.md"}) {
		t.Errorf("pull_request paths = %q", got)
	}
	if r.Report.Count(Manual) != 0 {
		t.Errorf("manual items:\n%s", reportText(r))
	}

	// Lists with exclusions do not add up: the merged filter runs for every change.
	r = convert(t,
		"a.yml", "on:\n  push: { paths: [src/**] }\njobs:\n  a:\n    steps: [{run: a}]\n",
		"b.yml", "on:\n  push: { paths-ignore: [src/**] }\njobs:\n  b:\n    steps: [{run: b}]\n")
	if r.File.On.Push.Paths != nil {
		t.Errorf("merged paths = %q", r.File.On.Push.Paths)
	}
}

func TestConvertWorkflowRun(t *testing.T) {
	r := convert(t,
		"ci.yml", "name: CI\non:\n  push: { branches: [main, dev] }\njobs:\n  test:\n    steps: [{run: make test}]\n  lint:\n    steps: [{run: make lint}]\n",
		"deploy.yml", `on:
  workflow_run: { workflows: [CI], types: [completed], branches: [main] }
jobs:
  deploy:
    if: github.event.workflow_run.conclusion == 'success'
    steps: [{run: ./deploy.sh}]
  notify:
    steps: [{run: ./notify.sh}]
  after-deploy:
    needs: deploy
    steps: [{run: ./smoke.sh}]
`)
	jobs := r.File.Jobs
	if d := jobs["deploy"]; !slices.Equal(d.Needs, []string{"test", "lint"}) || !strings.Contains(d.If, "branch == 'main'") || !strings.HasSuffix(d.If, "(success())") {
		t.Errorf("deploy = needs %v, if %q", d.Needs, d.If)
	}
	if n := jobs["notify"]; !slices.Equal(n.Needs, []string{"test", "lint"}) || !strings.HasSuffix(n.If, "&& always()") || strings.Contains(n.If, "'dev'") {
		t.Errorf("notify = needs %v, if %q", n.Needs, n.If)
	}
	if a := jobs["after-deploy"]; !slices.Equal(a.Needs, []string{"deploy"}) {
		t.Errorf("after-deploy needs %v", a.Needs)
	}
	item(t, r, Converted, "deploy.yml on.workflow_run")

	r = convert(t, "deploy.yml", "on:\n  workflow_run: { workflows: [Elsewhere] }\njobs:\n  a:\n    steps: [{run: x}]\n")
	if it := item(t, r, Manual, "deploy.yml on.workflow_run"); !strings.Contains(it.Why, "on.after") {
		t.Errorf("item = %+v", it)
	}
}
