package actions

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestDockerAction(t *testing.T) {
	if os.Getenv("HERO_TEST_CONTAINERS") != "1" {
		t.Skip("set HERO_TEST_CONTAINERS=1 to run against docker or podman")
	}
	r, h := newTestRunner(t, map[string]string{
		"d/action.yml": `inputs: {who: {default: x}}
runs:
  using: docker
  image: Dockerfile
  args: ["${{ inputs.who }}", "two words"]
  env: {FROM_ACTION: yes}
  post-entrypoint: /post.sh
`,
		"d/Dockerfile": "FROM alpine:3\nCOPY run.sh post.sh /\nENTRYPOINT [\"/run.sh\"]\n",
		"d/run.sh": `#!/bin/sh
set -e
echo "args: $1|$2 input: $INPUT_WHO env: $FROM_ACTION $FROM_JOB pwd: $(pwd)"
test -f marker
echo "greeting=hi $1" >> "$GITHUB_OUTPUT"
echo "FROM_DOCKER=1" >> "$GITHUB_ENV"
echo "SEEN=$1" >> "$GITHUB_STATE"
`,
		"d/post.sh": "#!/bin/sh\necho \"post saw $STATE_SEEN\"\n",
		"marker":    "",
	})
	r.Job.User = currentIDs()
	for _, f := range []string{"d/run.sh", "d/post.sh"} {
		if err := os.Chmod(r.Job.Workspace+"/"+f, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	res, err := r.Run(ctx, Step{Uses: "./d", With: map[string]string{"who": "Ada"}}, map[string]string{"FROM_JOB": "j"}, nil)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, h.log.String())
	}
	if res.Outputs["greeting"] != "hi Ada" || h.env["FROM_DOCKER"] != "1" || len(res.Posts) != 1 {
		t.Errorf("result %+v, env %q", res, h.env)
	}
	if err := res.Posts[0](ctx, false); err != nil {
		t.Fatal(err)
	}
	log := h.log.String()
	for _, want := range []string{"args: Ada|two words input: Ada env: yes j pwd: /github/workspace", "post saw Ada"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}

	if _, err := r.Run(ctx, Step{Uses: "docker://alpine:3", With: map[string]string{}}, nil, nil); err != nil {
		t.Errorf("docker://: %v\n%s", err, h.log.String())
	}
}
