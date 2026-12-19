package actions

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"strings"
)

// node runs a Node action with the machine's node (or the job
// container's). Its pre: runs just before main:, not at the start of the
// job as on GitHub; its post: runs at the end of the job. State saved
// in one reaches the next as STATE_<name>.
func (inv *invocation) node(ctx context.Context) (Result, error) {
	runs := inv.action.Runs
	state := map[string]string{}
	ctxs := inv.r.contexts(inv.env, inv.inputs, nil)
	if runs.Pre != "" {
		run, err := Condition(cmp.Or(runs.PreIf, "always()"), ctxs, statusFuncs(false))
		if err != nil {
			return Result{}, fmt.Errorf("pre-if: %w", err)
		}
		if run {
			if _, err := inv.runNode(ctx, runs.Pre, state); err != nil {
				return Result{}, fmt.Errorf("pre: %w", err)
			}
		}
	}
	outputs, err := inv.runNode(ctx, runs.Main, state)
	res := Result{Outputs: outputs}
	if runs.Post != "" {
		res.Posts = append(res.Posts, func(ctx context.Context, failed bool) error {
			run, err := Condition(cmp.Or(runs.PostIf, "always()"), ctxs, statusFuncs(failed))
			if err != nil || !run {
				return err
			}
			inv.r.Host.Printf("▶ post %s", inv.ref)
			_, err = inv.runNode(ctx, runs.Post, state)
			return err
		})
	}
	return res, err
}

// runNode runs one of the action's scripts, adding what it saves to
// state.
func (inv *invocation) runNode(ctx context.Context, script string, state map[string]string) (map[string]string, error) {
	f, err := inv.r.newFiles()
	if err != nil {
		return nil, err
	}
	env := inputEnv(inv.inputs)
	for k, v := range state {
		env["STATE_"+k] = v
	}
	w := newCommandWriter(inv.r.Host.Output(), inv.r.Host.Mask)
	runErr := inv.r.Host.Run(ctx, Process{
		Argv:   []string{"node", filepath.Join(inv.action.Dir, script)},
		Dir:    inv.r.Job.Workspace,
		Env:    inv.processEnv(f, env),
		Output: w,
	})
	if errors.Is(runErr, exec.ErrNotFound) {
		runErr = fmt.Errorf("%s is a Node action and node is not installed: install Node.js 20 or newer, or give the job a container: with node", inv.ref)
	}
	outputs, saved, err := f.finish(inv.r.Host, w)
	maps.Copy(state, saved)
	return outputs, errors.Join(runErr, err)
}

// inputEnv is INPUT_<NAME> for each input, as GitHub names them: spaces
// become '_' and letters upper case; '-' is kept.
func inputEnv(inputs map[string]string) map[string]string {
	env := map[string]string{}
	for name, v := range inputs {
		env["INPUT_"+strings.ToUpper(strings.ReplaceAll(name, " ", "_"))] = v
	}
	return env
}

func (inv *invocation) docker(context.Context) (Result, error) {
	return Result{}, fmt.Errorf("%s: docker actions are not supported yet", inv.ref)
}
