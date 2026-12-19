//go:build unix

package runner

import (
	"context"
	"strings"
	"testing"
)

func TestJobOutputsReachTheJobsThatNeedThem(t *testing.T) {
	result, out := runPipeline(t, context.Background(), `version: 1
jobs:
  build-image:
    steps:
      - run: echo "tag=v1" >> "$HERO_OUTPUT"
      - run: printf 'notes<<END\nfirst\nsecond\nEND\n' >> "$HERO_OUTPUT"
  test:
    matrix: {n: ["1", "2"]}
    steps:
      - run: echo "last=$HERO_MATRIX_N" >> "$HERO_OUTPUT"
  deploy:
    needs: [build-image, test]
    if: needs.build-image.outputs.tag == 'v1' && needs.test.outputs.never == ''
    steps:
      - run: |
          test "$HERO_NEEDS_BUILD_IMAGE_TAG" = v1
          test "$HERO_NEEDS_BUILD_IMAGE_NOTES" = "$(printf 'first\nsecond')"
          test "$HERO_NEEDS_TEST_LAST" = 2
  unrelated:
    steps:
      - run: test -z "$HERO_NEEDS_BUILD_IMAGE_TAG"
`, 1)
	if got := statuses(result); got["deploy"] != Success || got["unrelated"] != Success {
		t.Fatalf("statuses = %v\n%s", got, out)
	}
	for _, j := range result.Jobs {
		if j.ID == "build-image" && j.Outputs["tag"] != "v1" {
			t.Errorf("build-image outputs = %v", j.Outputs)
		}
	}
}

func TestBadOutputFailsTheJob(t *testing.T) {
	result, out := runPipeline(t, context.Background(), `version: 1
jobs:
  a:
    steps: [{run: 'echo "not an output" >> "$HERO_OUTPUT"'}]
`, 1)
	if got := statuses(result); got["a"] != Failed || !strings.Contains(out, "write name=value") {
		t.Errorf("statuses = %v\n%s", got, out)
	}
}
