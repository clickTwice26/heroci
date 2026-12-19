package actions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeAction(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoad(t *testing.T) {
	dir := writeAction(t, "action.yml", `name: Greet
inputs:
  who: { required: true }
  greeting: { default: Hello }
outputs:
  said: { value: "${{ steps.say.outputs.text }}" }
runs:
  using: composite
  steps:
    - id: say
      run: echo "text=${{ inputs.greeting }}" >> "$GITHUB_OUTPUT"
      shell: bash
`)
	a, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := a.Kind(); k != Composite || a.Inputs["who"].Required != "true" || a.Inputs["greeting"].Default != "Hello" ||
		a.Runs.Steps[0].Shell != "bash" || a.Outputs["said"].Value == "" || a.Dir != dir {
		t.Errorf("action = %+v", a)
	}

	for content, kind := range map[string]Kind{
		"runs: {using: node20, main: dist/index.js}": Node,
		"runs: {using: docker, image: Dockerfile}":   Docker,
	} {
		if a, err := Load(writeAction(t, "action.yaml", content)); err != nil || mustKind(a) != kind {
			t.Errorf("%s: %v", content, err)
		}
	}
	for content, msg := range map[string]string{
		"runs: {using: node20}": "not supported",
		"runs: {using: wasm}":   "not supported",
		"runs: [":               "read action.yml",
	} {
		if _, err := Load(writeAction(t, "action.yml", content)); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: err = %v", content, err)
		}
	}
	if _, err := Load(t.TempDir()); err == nil || !strings.Contains(err.Error(), "no action.yml") {
		t.Errorf("empty folder: %v", err)
	}
}

func mustKind(a *Action) Kind {
	k, _ := a.Kind()
	return k
}
