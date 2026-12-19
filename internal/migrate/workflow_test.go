package migrate

import (
	"slices"
	"strings"
	"testing"
)

const ciWorkflow = `name: CI
on:
  push:
    branches: [main]
    paths-ignore: ["docs/**"]
  pull_request:
  schedule:
    - cron: "0 3 * * *"
  workflow_dispatch:
    inputs:
      level:
        type: choice
        options: [quick, full]
        default: quick
env:
  GOFLAGS: -mod=readonly
  RETRIES: 3
jobs:
  test:
    runs-on: ubuntu-latest
    timeout-minutes: 10
    strategy:
      matrix:
        go: ["1.26", "1.27"]
    services:
      db: postgres:17
    steps:
      - uses: actions/checkout@v4
      - run: go test ./...
        env: { CGO_ENABLED: 0 }
  build:
    needs: test
    runs-on: [self-hosted, linux, gpu]
    outputs:
      version: ${{ steps.v.outputs.version }}
    steps:
      - id: v
        run: echo "version=1" >> "$GITHUB_OUTPUT"
`

func TestParseReadsEveryForm(t *testing.T) {
	w, err := Parse("ci.yml", []byte(ciWorkflow))
	if err != nil {
		t.Fatal(err)
	}
	if got := w.On.Order; !slices.Equal(got, []string{"push", "pull_request", "schedule", "workflow_dispatch"}) {
		t.Errorf("events = %v", got)
	}
	if ev := w.On.ByName["push"]; !slices.Equal(ev.Branches, []string{"main"}) || !slices.Equal(ev.Keys, []string{"branches", "paths-ignore"}) {
		t.Errorf("push = %+v", ev)
	}
	if got := w.On.ByName["schedule"].Crons; !slices.Equal(got, []string{"0 3 * * *"}) {
		t.Errorf("crons = %v", got)
	}
	if in := w.On.ByName["workflow_dispatch"].Inputs["level"]; in == nil || in.Default != "quick" || len(in.Options) != 2 {
		t.Errorf("input = %+v", in)
	}
	if w.Env["RETRIES"] != "3" {
		t.Errorf("numbers are kept as text: %v", w.Env)
	}
	if !slices.Equal(w.JobOrder, []string{"test", "build"}) {
		t.Errorf("job order = %v", w.JobOrder)
	}
	test, build := w.Jobs["test"], w.Jobs["build"]
	if !slices.Equal(test.RunsOn.Labels, []string{"ubuntu-latest"}) || test.TimeoutMinutes != "10" || test.Services["db"].Image != "postgres:17" {
		t.Errorf("test = %+v", test)
	}
	if !slices.Equal(build.Needs, []string{"test"}) || len(build.RunsOn.Labels) != 3 || !slices.Contains(build.Keys, "outputs") {
		t.Errorf("build = %+v", build)
	}
	if s := test.Steps[0]; s.Uses != "actions/checkout@v4" || !slices.Equal(s.Keys, []string{"uses"}) {
		t.Errorf("step = %+v", s)
	}
}

func TestParseShortForms(t *testing.T) {
	for name, on := range map[string]string{
		"string": "on: push",
		"list":   "on: [push, pull_request]",
	} {
		w, err := Parse("x.yml", []byte(on+"\njobs:\n  a:\n    runs-on: { group: big, labels: linux }\n    concurrency: deploy\n    steps: [{run: make}]\n"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if w.On.ByName["push"] == nil {
			t.Errorf("%s: no push event", name)
		}
		if r := w.Jobs["a"].RunsOn; r.Group != "big" || !slices.Equal(r.Labels, []string{"linux"}) {
			t.Errorf("%s: runs-on = %+v", name, r)
		}
	}
}

func TestParseRejectsNonWorkflows(t *testing.T) {
	for _, data := range []string{"name: x\n", "jobs: [\n"} {
		if _, err := Parse("x.yml", []byte(data)); err == nil || !strings.Contains(err.Error(), "x.yml") {
			t.Errorf("%q: err = %v", data, err)
		}
	}
}
