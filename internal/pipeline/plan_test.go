package pipeline

import (
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/errcode"
)

const testFile = `
version: 1
env: { A: pipeline, B: pipeline }
jobs:
  lint:
    steps:
      - run: go vet ./...
  test:
    matrix: { go: ["1.26", "1.27"] }
    env: { B: job }
    timeout: 5m
    steps:
      - name: unit
        run: go test ./...
  build:
    needs: [lint, test]
    steps:
      - run: |
          go build ./...
          echo done
  docs:
    steps:
      - run: make docs
`

func mustBuild(t *testing.T, only ...string) *Plan {
	t.Helper()
	f, err := config.Parse([]byte(testFile))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Build(f, only)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func ids(plan *Plan) string {
	var out []string
	for _, j := range plan.Jobs {
		out = append(out, j.ID)
	}
	return strings.Join(out, " ")
}

func TestBuildOrdersJobsAfterTheirNeeds(t *testing.T) {
	plan := mustBuild(t)
	want := "docs lint test[go=1.26] test[go=1.27] build"
	if got := ids(plan); got != want {
		t.Fatalf("order = %q, want %q", got, want)
	}
	build := plan.Jobs[4]
	if got := strings.Join(build.Needs, " "); got != "lint test[go=1.26] test[go=1.27]" {
		t.Errorf("build needs %q", got)
	}
	if build.Stage != 1 || plan.Jobs[0].Stage != 0 {
		t.Errorf("stages: build=%d docs=%d", build.Stage, plan.Jobs[0].Stage)
	}
}

func TestBuildFillsDefaultsAndEnv(t *testing.T) {
	plan := mustBuild(t)
	test := plan.Jobs[2]
	if test.Timeout != 5*time.Minute || plan.Jobs[0].Timeout != DefaultJobTimeout {
		t.Errorf("job timeouts: %v, %v", test.Timeout, plan.Jobs[0].Timeout)
	}
	if test.Steps[0].Timeout != DefaultStepTimeout {
		t.Errorf("step timeout = %v", test.Steps[0].Timeout)
	}
	if test.Env["A"] != "pipeline" || test.Env["B"] != "job" || test.Env["HERO_MATRIX_GO"] != "1.26" {
		t.Errorf("env = %v", test.Env)
	}
	if got := plan.Jobs[4].Steps[0].Name; got != "go build ./..." {
		t.Errorf("default step name = %q", got)
	}
}

func TestBuildSelectsJobsAndTheirNeeds(t *testing.T) {
	if got := ids(mustBuild(t, "build")); got != "lint test[go=1.26] test[go=1.27] build" {
		t.Errorf("got %q", got)
	}
	if got := ids(mustBuild(t, "docs")); got != "docs" {
		t.Errorf("got %q", got)
	}
}

func TestBuildUnknownJob(t *testing.T) {
	f, err := config.Parse([]byte(testFile))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Build(f, []string{"deploy"})
	if code, _ := errcode.Of(err); code != errcode.UnknownJob {
		t.Fatalf("code = %q, want %s", code, errcode.UnknownJob)
	}
}

func TestBuildCarriesSecretNames(t *testing.T) {
	f, err := config.Parse([]byte("version: 1\njobs:\n  a:\n    secrets: [DB]\n    matrix: {go: ['1', '2']}\n    steps: [{run: x}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Build(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, job := range plan.Jobs {
		if len(job.Secrets) != 1 || job.Secrets[0] != "DB" {
			t.Errorf("%s secrets = %v", job.ID, job.Secrets)
		}
	}
}

func TestPlanContainers(t *testing.T) {
	f, err := config.Parse([]byte(`version: 1
jobs:
  test:
    matrix: { go: ["1.26", "1.27"] }
    container: golang:${HERO_MATRIX_GO}
    services:
      db: { image: postgres:17, ports: [5432], health: pg_isready }
    steps: [{run: go test}]
`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Build(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	var images []string
	for _, j := range p.Jobs {
		images = append(images, j.Container)
		if len(j.Services) != 1 || j.Services[0].Name != "db" || j.Services[0].Ports[0] != 5432 {
			t.Errorf("%s services = %+v", j.ID, j.Services)
		}
	}
	if strings.Join(images, ",") != "golang:1.26,golang:1.27" {
		t.Errorf("images = %v", images)
	}
}

func TestBuildRefusesAnEmptyMatrix(t *testing.T) {
	f, err := config.Parse([]byte("version: 1\njobs:\n  a:\n    matrix: {os: [linux], exclude: [{os: linux}]}\n    steps: [{run: x}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build(f, nil); err == nil || !strings.Contains(err.Error(), "no combination") {
		t.Errorf("err = %v", err)
	}
}
