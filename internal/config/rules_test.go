package config

import (
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
)

func TestValidationRules(t *testing.T) {
	tests := []struct {
		name     string
		jobs     string // YAML for the jobs: section, indented by two spaces
		wantCode errcode.Code
		wantMsg  string
	}{
		{"no steps", "  a: {}\n", errcode.ConfigInvalid, "jobs.a: at least one step"},
		{"empty job", "  a:\n", errcode.ConfigInvalid, "job is empty"},
		{"step without run", "  a:\n    steps:\n      - name: x\n", errcode.ConfigInvalid, "line 5: jobs.a.steps.[0]: step needs a `run:`"},
		{"bad job name", "  'a b':\n    steps: [{run: x}]\n", errcode.ConfigInvalid, "job name may only use"},
		{"unknown need", "  a:\n    needs: [b]\n    steps: [{run: x}]\n", errcode.UnknownJob, `line 4: jobs.a.needs: unknown job "b"`},
		{"needs itself", "  a:\n    needs: [a]\n    steps: [{run: x}]\n", errcode.DependencyCycle, "cannot need itself"},
		{"need listed twice", "  a:\n    steps: [{run: x}]\n  b:\n    needs: [a, a]\n    steps: [{run: x}]\n", errcode.ConfigInvalid, "listed twice"},
		{"bad env name", "  a:\n    env: {1X: y}\n    steps: [{run: x}]\n", errcode.ConfigInvalid, "not a valid environment variable"},
		{"reserved env", "  a:\n    steps:\n      - run: x\n        env: {HERO_SHA: y}\n", errcode.ConfigInvalid, "reserved"},
		{"empty matrix", "  a:\n    matrix: {go: []}\n    steps: [{run: x}]\n", errcode.ConfigInvalid, "at least one value"},
		{"bad job if", "  a:\n    if: branch ==\n    steps: [{run: x}]\n", errcode.ExpressionSyntax, "line 4: jobs.a.if: expression ends too early"},
		{"bad step if", "  a:\n    steps:\n      - run: x\n        if: (true\n", errcode.ExpressionSyntax, "missing ')'"},
		{"bad secret name", "  a:\n    secrets: [db-url]\n    steps: [{run: x}]\n", errcode.ConfigInvalid, "line 4: jobs.a.secrets: \"db-url\" is not a valid"},
		{"reserved secret", "  a:\n    secrets: [HERO_X]\n    steps: [{run: x}]\n", errcode.ConfigInvalid, "reserved"},
		{"secret twice", "  a:\n    secrets: [DB, DB]\n    steps: [{run: x}]\n", errcode.ConfigInvalid, "DB is listed twice"},
		{"secret also in env", "  a:\n    env: {DB: x}\n    secrets: [DB]\n    steps: [{run: x}]\n", errcode.ConfigInvalid, "also set in env"},
		{"absolute input", "  a:\n    steps:\n      - run: x\n        inputs: [/etc/passwd]\n", errcode.ConfigInvalid, "must be relative"},
		{"input outside repo", "  a:\n    steps:\n      - run: x\n        inputs: [../x]\n", errcode.ConfigInvalid, ".. segment"},
		{"negative timeout", "  a:\n    timeout: -1m\n    steps: [{run: x}]\n", errcode.ConfigInvalid, "must be positive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte("version: 1\njobs:\n" + tt.jobs))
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

func TestSecretsReachThePlanParsed(t *testing.T) {
	f, err := Parse([]byte("version: 1\njobs:\n  a:\n    secrets: [DB, API_KEY]\n    steps: [{run: x}]\n"))
	if err != nil || len(f.Jobs["a"].Secrets) != 2 {
		t.Fatalf("secrets = %v, %v", f, err)
	}
}

func TestJobNamesAreSorted(t *testing.T) {
	f := &File{Jobs: map[string]*Job{"b": {}, "a": {}, "c": {}}}
	if got := strings.Join(JobNames(f), ","); got != "a,b,c" {
		t.Errorf("JobNames = %s", got)
	}
}

func TestConcurrencyRules(t *testing.T) {
	const jobs = "jobs:\n  a:\n    steps: [{run: x}]\n"
	for _, tt := range []struct{ yaml, wantMsg string }{
		{"concurrency: {group: ''}\n", "a group name is required"},
		{"concurrency: {group: 'deploy-${sha}'}\n", "unknown ${sha}"},
	} {
		_, err := Parse([]byte("version: 1\n" + tt.yaml + jobs))
		if err == nil || !strings.Contains(err.Error(), tt.wantMsg) {
			t.Errorf("%q: error %v, want %q", tt.yaml, err, tt.wantMsg)
		}
	}
	f, err := Parse([]byte("version: 1\nconcurrency: {group: 'deploy-${branch}', cancel_in_progress: true}\n" + jobs))
	if err != nil || f.Concurrency == nil || !f.Concurrency.CancelInProgress {
		t.Fatalf("valid concurrency: %+v, %v", f, err)
	}
}

func TestManualInputRules(t *testing.T) {
	const jobs = "jobs:\n  a:\n    steps: [{run: x}]\n"
	for _, tt := range []struct{ yaml, wantMsg string }{
		{"on: {manual: {inputs: {1x: {}}}}\n", "input names may only use"},
		{"on: {manual: {inputs: {level: {default: big, options: [quick, full]}}}}\n", `"big" is not one of the options`},
		{"on: {manual: {inputs: {level: {default: x, required: true}}}}\n", "required or has a default"},
	} {
		_, err := Parse([]byte("version: 1\n" + tt.yaml + jobs))
		if err == nil || !strings.Contains(err.Error(), tt.wantMsg) {
			t.Errorf("%q: error %v, want %q", tt.yaml, err, tt.wantMsg)
		}
	}
	f, err := Parse([]byte("version: 1\non: {manual: {inputs: {level: {default: quick, options: [quick, full]}}}}\n" + jobs))
	if err != nil || f.On.Manual.Inputs["level"].Default != "quick" {
		t.Fatalf("valid inputs: %v", err)
	}
}

func TestScheduleRules(t *testing.T) {
	const jobs = "jobs:\n  a:\n    steps: [{run: x}]\n"
	_, err := Parse([]byte("version: 1\non:\n  schedule: ['0 3 * * *', '61 * * * *']\n" + jobs))
	if err == nil || !strings.Contains(err.Error(), "on.schedule.[1]") {
		t.Errorf("error = %v, want one for the second schedule", err)
	}
}

func TestTriggerPathRules(t *testing.T) {
	const jobs = "jobs:\n  a:\n    steps: [{run: x}]\n"
	for paths, want := range map[string]string{
		"['src/**', '!src/*.md']": "",
		"['**', '']":              "on.push.paths.[1]",
		"['!docs/**']":            "nothing is selected before it",
	} {
		_, err := Parse([]byte("version: 1\non:\n  push: {paths: " + paths + "}\n" + jobs))
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("paths %s: error = %v, want %q", paths, err, want)
		}
	}
}

func TestCacheRules(t *testing.T) {
	for _, tt := range []struct{ yaml, wantMsg string }{
		{"cache: [{paths: [node_modules]}]\njobs:\n  a:\n    steps: [{run: x}]\n", "needs `key:`"},
		{"jobs:\n  a:\n    cache: [{key: [go.sum], paths: [~/go]}]\n    steps: [{run: x}]\n", "home directory"},
		{"jobs:\n  a:\n    cache: [{key: [go.sum], paths: [../x]}]\n    steps: [{run: x}]\n", ".. segment"},
		{"jobs:\n  a:\n    cache: [{key: [go.sum], paths: ['dist/*']}]\n    steps: [{run: x}]\n", "without wildcards"},
	} {
		_, err := Parse([]byte("version: 1\n" + tt.yaml))
		if err == nil || !strings.Contains(err.Error(), tt.wantMsg) {
			t.Errorf("%q: error %v, want %q", tt.yaml, err, tt.wantMsg)
		}
	}
}

func TestArtifactRules(t *testing.T) {
	for _, tt := range []struct{ yaml, wantMsg string }{
		{"    artifacts: {when: always}\n", "need `paths:`"},
		{"    artifacts: {paths: [dist], when: sometimes}\n", "must be one of"},
		{"    artifacts: {paths: [/dist]}\n", "must be relative"},
	} {
		_, err := Parse([]byte("version: 1\njobs:\n  a:\n" + tt.yaml + "    steps: [{run: x}]\n"))
		if err == nil || !strings.Contains(err.Error(), tt.wantMsg) {
			t.Errorf("%q: error %v, want %q", tt.yaml, err, tt.wantMsg)
		}
	}
}

func TestContainerRules(t *testing.T) {
	f, err := Parse([]byte("version: 1\njobs:\n  a:\n    container: golang:1.27\n    services:\n      db: {image: postgres:17, ports: [5432], health: pg_isready}\n    steps: [{run: x}]\n"))
	if err != nil || f.Jobs["a"].Container.Image != "golang:1.27" || f.Jobs["a"].Services["db"].Ports[0] != 5432 {
		t.Fatalf("parse: %+v, %v", f, err)
	}
	for _, tt := range []struct{ yaml, wantMsg string }{
		{"    container: {image: ''}\n", "needs an image"},
		{"    services: {db: {env: {A: b}}}\n", "a service needs an image"},
		{"    services: {db: {image: x, ports: [70000]}}\n", "is not a port"},
	} {
		_, err := Parse([]byte("version: 1\njobs:\n  a:\n" + tt.yaml + "    steps: [{run: x}]\n"))
		if err == nil || !strings.Contains(err.Error(), tt.wantMsg) {
			t.Errorf("%q: error %v, want %q", tt.yaml, err, tt.wantMsg)
		}
	}
}

func TestRunsOnRule(t *testing.T) {
	_, err := Parse([]byte("version: 1\njobs:\n  a:\n    runs_on: [linux, 'bad label']\n    steps: [{run: x}]\n"))
	if err == nil || !strings.Contains(err.Error(), `label "bad label"`) {
		t.Errorf("error = %v", err)
	}
}

func TestAfterRules(t *testing.T) {
	const jobs = "jobs:\n  a:\n    steps: [{run: x}]\n"
	for after, want := range map[string]string{
		"[{repo: acme/lib, branches: [main], status: [success, failed]}]": "",
		"[{branches: [main]}]":                 "needs `repo: owner/name`",
		"[{repo: lib}]":                        "needs `repo: owner/name`",
		"[{repo: acme/lib, status: [done]}]":   `"done" is not one of`,
		"[{repo: acme/lib, branches: ['[a']}]": "not a valid pattern",
		"[{repo: acme/lib, unknown: x}]":       "unknown",
	} {
		_, err := Parse([]byte("version: 1\non:\n  after: " + after + "\n" + jobs))
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("after %s: error = %v, want %q", after, err, want)
		}
	}
	f, _ := Parse([]byte("version: 1\non:\n  after: [{repo: acme/lib}]\n" + jobs))
	if got := f.On.After[0].Statuses(); len(got) != 1 || got[0] != "success" {
		t.Errorf("default status = %v", got)
	}
}

func TestActionStepRules(t *testing.T) {
	for steps, want := range map[string]string{
		"[{uses: actions/setup-node@v4, with: {node-version: '22'}, id: node}]": "",
		"[{uses: ./.github/actions/x}, {uses: docker://alpine}]":                "",
		"[{run: x, uses: a/b@v1}]":                                              "not both",
		"[{name: nothing}]":                                                     "needs a `run:` command or an action",
		"[{uses: setup-node}]":                                                  "write owner/repo@version",
		"[{run: x, with: {a: b}}]":                                              "this step has no `uses:`",
		"[{uses: a/b@v1, inputs: [x]}]":                                         "cannot be skipped",
		"[{run: x, id: a}, {run: y, id: a}]":                                    `another step of the job has the id "a"`,
		"[{run: x, id: 'a b'}]":                                                 "a step id may only use",
	} {
		_, err := Parse([]byte("version: 1\njobs:\n  a:\n    steps: " + steps + "\n"))
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("steps %s: error = %v, want %q", steps, err, want)
		}
	}
}
