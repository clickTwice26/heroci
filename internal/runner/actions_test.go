//go:build unix

package runner

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/secrets"
)

const versionAction = `inputs:
  base: { default: "1.0" }
outputs:
  version: { value: "${{ steps.v.outputs.version }}" }
runs:
  using: composite
  steps:
    - id: v
      shell: bash
      run: |
        echo "version=${{ inputs.base }}.7" >> "$GITHUB_OUTPUT"
        echo "FROM_ACTION=yes" >> "$GITHUB_ENV"
        mkdir -p "$RUNNER_TEMP/bin" && printf '#!/bin/sh\necho tool-ran\n' > "$RUNNER_TEMP/bin/mytool"
        chmod +x "$RUNNER_TEMP/bin/mytool" && echo "$RUNNER_TEMP/bin" >> "$GITHUB_PATH"
        test -z "$TOKEN" || { echo "the job's secret leaked into the action"; exit 1; }
        echo "given=${{ env.GIVEN }}"
        echo "::add-mask::computed-value"
        echo "masked=computed-value"
`

func TestActionSteps(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not installed")
	}
	f, err := config.Parse([]byte(`version: 1
jobs:
  build:
    secrets: [TOKEN]
    steps:
      - id: ver
        uses: ./.github/actions/version
        with: { base: "2.${{ env.MINOR }}" }
        env: { GIVEN: "${{ secrets.TOKEN }}" }
      - id: check
        run: |
          echo "changed=yes" >> "$HERO_OUTPUT"
      - if: steps.check.outputs.changed == 'yes'
        run: test "$HERO_STEPS_CHECK_CHANGED" = yes && echo run-step-output-seen
      - run: |
          test "$HERO_STEPS_VER_VERSION" = 2.5.7
          test "$FROM_ACTION" = yes
          mytool
      - if: steps.ver.outputs.version == '2.5.7' && steps.none.outputs.x == ''
        run: echo conditional-ran
      - uses: ./.github/actions/post
    env: { MINOR: "5" }
`))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := pipeline.Build(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	opts := testOptions(t, &out)
	opts.ActionsDir = t.TempDir()
	opts.Secrets = map[string]string{"TOKEN": "s3cr3t-value"}
	opts.Log.Mask(secrets.NewMasker([]string{"s3cr3t-value"}).Mask) // as the server does
	write := func(name, content string) {
		p := filepath.Join(opts.Dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".github/actions/version/action.yml", versionAction)
	write(".github/actions/post/action.yml", "runs: {using: node20, main: main.js, post: post.js}\n")
	write(".github/actions/post/main.js", "")
	write(".github/actions/post/post.js", `console.log("post-ran")`)
	if _, err := exec.LookPath("node"); err != nil {
		f.Jobs["build"].Steps = f.Jobs["build"].Steps[:5]
		plan, _ = pipeline.Build(f, nil)
	}

	result := Run(context.Background(), plan, opts)
	log := out.String()
	if got := statuses(result); got["build"] != Success {
		t.Fatalf("statuses = %v\n%s", got, log)
	}
	for _, want := range []string{"tool-ran", "conditional-ran", "given=***", "masked=***", "run-step-output-seen"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "s3cr3t-value") {
		t.Errorf("the secret was logged:\n%s", log)
	}
	if _, err := exec.LookPath("node"); err == nil && !strings.Contains(log, "post-ran") {
		t.Errorf("the post step did not run:\n%s", log)
	}
}
