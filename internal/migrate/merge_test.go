package migrate

import (
	"slices"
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
