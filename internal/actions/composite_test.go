package actions

import (
	"context"
	"strings"
	"testing"
)

const greetAction = `name: Greet
inputs:
  who: { required: true }
  greeting: { default: "Hello from ${{ github.repository }}" }
outputs:
  said: { value: "${{ steps.say.outputs.text }}" }
  upper: { value: "${{ steps.inner.outputs.upper }}" }
runs:
  using: composite
  steps:
    - id: say
      shell: bash
      run: |
        echo "${{ inputs.greeting }}, ${{ inputs.who }}"
        echo "text=${{ inputs.greeting }}, ${{ inputs.who }}" >> "$GITHUB_OUTPUT"
        echo "GREETED=${{ inputs.who }}" >> "$GITHUB_ENV"
        mkdir -p "$RUNNER_TEMP/bin" && echo "$RUNNER_TEMP/bin" >> "$GITHUB_PATH"
        echo "::add-mask::${{ inputs.who }}"
    - id: inner
      uses: ./actions/upper
      with: { text: "${{ steps.say.outputs.text }}" }
    - name: only on failure
      if: failure()
      shell: bash
      run: echo SHOULD-NOT-RUN
    - name: allowed to fail
      continue-on-error: true
      shell: sh
      run: exit 3
    - name: sees the env
      shell: bash
      working-directory: sub
      run: test "$GREETED" = "${{ inputs.who }}" && test -n "$GITHUB_ACTION_PATH" && pwd
`

const upperAction = `inputs: { text: {} }
outputs:
  upper: { value: "${{ steps.u.outputs.upper }}" }
runs:
  using: composite
  steps:
    - id: u
      shell: python
      run: |
        import os
        with open(os.environ["GITHUB_OUTPUT"], "a") as f:
            f.write("upper=" + "${{ inputs.text }}".upper() + "\n")
`

func TestCompositeAction(t *testing.T) {
	r, h := newTestRunner(t, map[string]string{
		"actions/greet/action.yml": greetAction,
		"actions/upper/action.yml": upperAction,
		"sub/.keep":                "",
	})
	r.Job.Matrix = map[string]string{"os": "linux"}
	r.Job.Needs = map[string]map[string]string{"build": {"tag": "v1"}}
	up, err := r.Run(context.Background(), Step{Uses: "./actions/upper", With: map[string]string{
		"text": "${{ matrix.os }}-${{ needs.build.outputs.tag }}-${{ needs.build.result }}"}}, nil, nil)
	if err != nil || up.Outputs["upper"] != "LINUX-V1-SUCCESS" {
		t.Fatalf("matrix and needs: %q, %v", up.Outputs, err)
	}
	if got := r.steps; len(got) != 0 {
		t.Errorf("a step without an id was recorded: %v", got)
	}
	res, err := r.Run(context.Background(), Step{ID: "g", Uses: "./actions/greet", With: map[string]string{"who": "${{ env.NAME }}"}},
		map[string]string{"NAME": "Ada"}, nil)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, h.log.String())
	}
	if res.Outputs["said"] != "Hello from acme/app, Ada" || res.Outputs["upper"] != "HELLO FROM ACME/APP, ADA" {
		t.Errorf("outputs = %q", res.Outputs)
	}
	log := h.log.String()
	for _, want := range []string{"Hello from acme/app, Ada", "▷ allowed to fail", "! allowed to fail failed", "/sub\n"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "SHOULD-NOT-RUN") || strings.Contains(log, "::add-mask::") {
		t.Errorf("log:\n%s", log)
	}
	if h.env["GREETED"] != "Ada" || len(h.path) != 1 || len(h.masked) != 1 || h.masked[0] != "Ada" {
		t.Errorf("env %q, path %q, masked %q", h.env, h.path, h.masked)
	}
	if got := r.steps["g"].(map[string]any)["outputs"].(map[string]any)["said"]; got != "Hello from acme/app, Ada" {
		t.Errorf("steps.g.outputs.said = %v", got)
	}
}

func TestCompositeActionFails(t *testing.T) {
	r, h := newTestRunner(t, map[string]string{
		"a/action.yml": `runs:
  using: composite
  steps:
    - { name: breaks, shell: bash, run: "exit 1" }
    - { name: cleanup, if: failure(), shell: bash, run: "echo CLEANING" }
    - { name: skipped, shell: bash, run: "echo NEVER" }
`,
		"loop/action.yml":    "runs: {using: composite, steps: [{uses: ./loop}]}\n",
		"noshell/action.yml": "runs: {using: composite, steps: [{run: echo}]}\n",
	})
	ctx := context.Background()
	_, err := r.Run(ctx, Step{ID: "a", Uses: "./a"}, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "breaks") {
		t.Errorf("err = %v", err)
	}
	if log := h.log.String(); !strings.Contains(log, "CLEANING") || strings.Contains(log, "NEVER") {
		t.Errorf("log:\n%s", log)
	}
	if r.steps["a"].(map[string]any)["outcome"] != "failure" {
		t.Errorf("steps.a = %v", r.steps["a"])
	}
	if _, err := r.Run(ctx, Step{Uses: "./loop"}, nil, nil); err == nil || !strings.Contains(err.Error(), "levels deep") {
		t.Errorf("loop: %v", err)
	}
	if _, err := r.Run(ctx, Step{Uses: "./noshell"}, nil, nil); err == nil || !strings.Contains(err.Error(), "needs a shell (shell: bash)") {
		t.Errorf("no shell: %v", err)
	}
	if _, err := r.Run(ctx, Step{Uses: "./a", With: map[string]string{"x": "${{ secrets.NOPE }}"}}, nil, nil); err == nil ||
		!strings.Contains(err.Error(), "secret NOPE, which is not in its job's `secrets:` list") {
		t.Errorf("unknown secret: %v", err)
	}
}

func TestFetchedAction(t *testing.T) {
	base, sha := fakeGitHub(t, map[string]string{
		"sub/action.yml": "inputs: {x: {default: def}}\nruns: {using: composite, steps: [{shell: bash, run: 'echo \"x=${{ inputs.x }} $GITHUB_ACTION_REPOSITORY@$GITHUB_ACTION_REF\"'}]}\n",
	})
	r, h := newTestRunner(t, nil)
	r.Cache.BaseURL = base
	if _, err := r.Run(context.Background(), Step{Uses: "acme/hello/sub@v1", With: map[string]string{"y": "1"}}, nil,
		map[string]string{"TOKEN": "t"}); err != nil {
		t.Fatalf("Run: %v\n%s", err, h.log.String())
	}
	log := h.log.String()
	for _, want := range []string{"acme/hello/sub@v1 is commit " + sha, "x=def acme/hello@v1", `takes no input "y"`} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
}
