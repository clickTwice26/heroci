package migrate

import (
	"slices"
	"testing"
)

func TestShellVars(t *testing.T) {
	out, secrets, unknown := shellVars(`echo ${{ github.sha }} ${{matrix.go-version}} ${{ secrets.NPM_TOKEN }} ${{ inputs.level }} ${{ github.event.inputs.dry-run }} ${{ env.HOME }} ${{ steps.v.outputs.x }} ${{ secrets.GITHUB_TOKEN }} ${{ needs.build-image.outputs.tag }} ${{ github.ref_name }}`)
	want := `echo ${HERO_SHA} ${HERO_MATRIX_GO_VERSION} ${NPM_TOKEN} ${HERO_INPUT_LEVEL} ${HERO_INPUT_DRY_RUN} ${HOME} ${{ steps.v.outputs.x }} ${{ secrets.GITHUB_TOKEN }} ${HERO_NEEDS_BUILD_IMAGE_TAG} ${HERO_REF}`
	if out != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
	if !slices.Equal(secrets, []string{"NPM_TOKEN"}) {
		t.Errorf("secrets = %v", secrets)
	}
	if !slices.Equal(unknown, []string{"${{ steps.v.outputs.x }}", "${{ secrets.GITHUB_TOKEN }}"}) {
		t.Errorf("unknown = %v", unknown)
	}
}

func TestCondition(t *testing.T) {
	tests := []struct{ gh, want string }{
		{"github.ref == 'refs/heads/main'", "branch == 'main'"},
		{"${{ github.event_name == 'push' && github.ref == 'refs/heads/main' }}", "(event == 'push' || event == 'tag') && branch == 'main'"},
		{"github.event_name != 'push'", "(event != 'push' && event != 'tag')"},
		{"github.event_name == 'pull_request'", "event == 'pull_request'"},
		{"github.ref == 'refs/tags/v1'", "tag == 'v1'"},
		{"startsWith(github.ref, 'refs/tags/') && !startsWith(github.ref, 'refs/heads/')", "tag != '' && !branch != ''"},
		{"needs.build.outputs.ok == 'true'", "needs.build.outputs.ok == 'true'"},
		{"github.event_name != 'workflow_dispatch'", "event != 'manual'"},
		{"failure()", "failure()"},
		{"always() && matrix.os == 'linux'", "always() && matrix.os == 'linux'"},
		{"!(github.ref_name == 'dev') || inputs.full == 'true'", "!(branch == 'dev') || inputs.full == 'true'"},
		{"github.event.inputs.level == 'full'", "inputs.level == 'full'"},
		{"inputs.dry-run == 'true'", "inputs.dry_run == 'true'"},
		{"'main' == github.ref_name", "'main' == branch"},
		{"github.event.workflow_run.conclusion == 'success'", "success()"},
		{"github.event.workflow_run.conclusion != 'success'", "failure()"},
		{"github.event.workflow_run.conclusion == 'failure'", "failure()"},
	}
	for _, tt := range tests {
		got, err := condition(tt.gh)
		if err != nil || got != tt.want {
			t.Errorf("%s:\ngot  %q, %v\nwant %q", tt.gh, got, err, tt.want)
		}
	}
}

func TestConditionRefusesWhatHeroCannotSay(t *testing.T) {
	for _, gh := range []string{
		"cancelled()",
		"startsWith(github.ref, 'refs/tags/v')",
		"startsWith(github.head_ref, 'refs/tags/')",
		"github.event_name == 'release'",
		"github.ref",
		"github.run_attempt > 1",
		"contains(github.event.head_commit.message, '[skip]')",
		"steps.test.outcome == 'success'",
		"github.ref_name == 'it''s'",
		"matrix.os == 'linux' &&",
		"github.event.workflow_run.conclusion == 'skipped'",
	} {
		if got, err := condition(gh); err == nil {
			t.Errorf("%s: translated to %q, want an error", gh, got)
		}
	}
}
