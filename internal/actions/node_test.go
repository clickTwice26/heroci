package actions

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

const nodeAction = `name: Node thing
inputs:
  node-version: { default: "20" }
outputs:
  doubled: {}
runs:
  using: node20
  pre: pre.js
  main: main.js
  post: post.js
  post-if: success()
`

const nodeMain = `const fs = require("fs");
const v = process.env["INPUT_NODE-VERSION"];
console.log("main got " + v + " and pre state " + process.env.STATE_FROM_PRE);
fs.appendFileSync(process.env.GITHUB_OUTPUT, "doubled=" + (Number(v) * 2) + "\n");
fs.appendFileSync(process.env.GITHUB_STATE, "FROM_MAIN=m\n");
console.log("::save-state name=OLD::o");
`

func TestNodeAction(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}
	r, h := newTestRunner(t, map[string]string{
		"n/action.yml":   nodeAction,
		"n/pre.js":       `require("fs").appendFileSync(process.env.GITHUB_STATE, "FROM_PRE=p\n");`,
		"n/main.js":      nodeMain,
		"n/post.js":      `console.log("post sees " + process.env.STATE_FROM_PRE + process.env.STATE_FROM_MAIN + process.env.STATE_OLD);`,
		"bad/action.yml": "runs: {using: node20, main: bad.js}\n",
		"bad/bad.js":     "process.exit(2)",
	})
	ctx := context.Background()
	res, err := r.Run(ctx, Step{Uses: "./n", With: map[string]string{"node-version": "21"}}, nil, nil)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, h.log.String())
	}
	if res.Outputs["doubled"] != "42" || len(res.Posts) != 1 {
		t.Fatalf("result = %+v", res)
	}
	if err := res.Posts[0](ctx, true); err != nil || strings.Contains(h.log.String(), "post sees") {
		t.Errorf("post-if: success() ran after a failure: %v", err)
	}
	if err := res.Posts[0](ctx, false); err != nil {
		t.Fatal(err)
	}
	log := h.log.String()
	for _, want := range []string{"main got 21 and pre state p", "▶ post ./n", "post sees pmo"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	if _, err := r.Run(ctx, Step{Uses: "./bad"}, nil, nil); err == nil {
		t.Error("a failing action succeeded")
	}
}
