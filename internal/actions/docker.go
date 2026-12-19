package actions

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/container"
)

// Paths inside a Docker action's container, as on GitHub.
const (
	dockerWorkspace = "/github/workspace"
	dockerFiles     = "/github/file_commands"
	dockerHome      = "/github/home"
	dockerTemp      = "/github/runner_temp"
)

// docker runs a Docker action, beside the job's container if it has one.
// It runs as heroci's user, not root as on GitHub, so the files it
// writes in the workspace stay heroci's; an action that must be root
// fails.
func (inv *invocation) docker(ctx context.Context) (Result, error) {
	engine, err := inv.r.Host.Engine()
	if err != nil {
		return Result{}, fmt.Errorf("%s is a Docker action: %w", inv.ref, err)
	}
	image, err := inv.image(ctx, engine)
	if err != nil {
		return Result{}, err
	}
	runs := inv.action.Runs
	ctxs := inv.r.contexts(inv.env, inv.inputs, nil)
	var args []string
	for _, a := range runs.Args {
		v, err := Interpolate(a, ctxs, nil)
		if err != nil {
			return Result{}, fmt.Errorf("args: %w", err)
		}
		args = append(args, v)
	}
	runsEnv, err := interpolateMap(runs.Env, ctxs)
	if err != nil {
		return Result{}, fmt.Errorf("runs.env: %w", err)
	}
	state := map[string]string{}
	run := func(ctx context.Context, entrypoint string, args []string) (map[string]string, error) {
		return inv.runContainer(ctx, engine, image, entrypoint, args, runsEnv, state)
	}
	if runs.PreEntrypoint != "" {
		if ok, err := Condition(cmp.Or(runs.PreIf, "always()"), ctxs, statusFuncs(false)); err != nil || ok {
			if err == nil {
				_, err = run(ctx, runs.PreEntrypoint, nil)
			}
			if err != nil {
				return Result{}, fmt.Errorf("pre-entrypoint: %w", err)
			}
		}
	}
	outputs, err := run(ctx, runs.Entrypoint, args)
	res := Result{Outputs: outputs}
	if runs.PostEntrypoint != "" {
		res.Posts = append(res.Posts, func(ctx context.Context, failed bool) error {
			ok, err := Condition(cmp.Or(runs.PostIf, "always()"), ctxs, statusFuncs(failed))
			if err != nil || !ok {
				return err
			}
			inv.r.Host.Printf("▶ post %s", inv.ref)
			_, err = run(ctx, runs.PostEntrypoint, nil)
			return err
		})
	}
	return res, err
}

// image returns the action's image, building its Dockerfile if it has
// one. The engine's layer cache makes building again cheap.
func (inv *invocation) image(ctx context.Context, engine *container.Engine) (string, error) {
	image := inv.action.Runs.Image
	if name, ok := strings.CutPrefix(image, "docker://"); ok {
		return name, nil
	}
	if image == "" {
		return "", fmt.Errorf("%s: runs.image is empty", inv.ref)
	}
	dockerfile := filepath.Join(inv.action.Dir, image)
	if rel, err := filepath.Rel(inv.action.Dir, dockerfile); err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("%s: runs.image %q is outside the action", inv.ref, image)
	}
	sum := sha256.Sum256([]byte(dockerfile))
	tag := "hero-action-" + hex.EncodeToString(sum[:8])
	inv.r.Host.Printf("  building %s", image)
	err := inv.r.Host.Run(ctx, Process{
		Argv:   engine.BuildArgs(tag, dockerfile, inv.action.Dir),
		Dir:    inv.action.Dir,
		Output: inv.r.Host.Output(),
		OnHost: true,
	})
	if err != nil {
		return "", fmt.Errorf("%s: build %s: %w", inv.ref, image, err)
	}
	return tag, nil
}

// runContainer runs the image once. Variables reach the container by
// name only (--env NAME); their values travel in the engine command's
// environment, never on its command line.
func (inv *invocation) runContainer(ctx context.Context, engine *container.Engine, image, entrypoint string,
	args []string, runsEnv, state map[string]string) (map[string]string, error) {
	f, err := inv.r.newFiles()
	if err != nil {
		return nil, err
	}
	home := filepath.Join(inv.r.Job.Temp, "home")
	if err := os.MkdirAll(home, 0o777); err != nil { //nolint:gosec // the container may run as another user
		return nil, err
	}
	env := maps.Clone(inv.r.stringEnv(inv.ctxs))
	maps.Copy(env, inv.processEnv(f, inputEnv(inv.inputs)))
	maps.Copy(env, runsEnv)
	for k, v := range state {
		env["STATE_"+k] = v
	}
	inside := func(p string) string { return filepath.ToSlash(filepath.Join(dockerFiles, filepath.Base(p))) }
	maps.Copy(env, map[string]string{
		"HOME": dockerHome, "GITHUB_WORKSPACE": dockerWorkspace, "RUNNER_TEMP": dockerTemp,
		"GITHUB_OUTPUT": inside(f.output), "GITHUB_ENV": inside(f.env), "GITHUB_PATH": inside(f.path),
		"GITHUB_STATE": inside(f.state), "GITHUB_STEP_SUMMARY": inside(f.summary), "GITHUB_EVENT_PATH": inside(f.ev),
		"GITHUB_ACTION_PATH": "", "RUNNER_TOOL_CACHE": "",
	})
	w := newCommandWriter(inv.r.Host.Output(), inv.r.Host.Mask)
	runErr := inv.r.Host.Run(ctx, Process{
		Argv: engine.ActionArgs(container.Action{
			Image: image, Entrypoint: entrypoint, Args: args, Workdir: dockerWorkspace, User: inv.r.Job.User,
			EnvKeys: slices.Collect(maps.Keys(env)),
			Mounts: map[string]string{
				inv.r.Job.Workspace: dockerWorkspace, f.dir: dockerFiles, home: dockerHome,
				filepath.Join(inv.r.Job.Temp, "tmp"): dockerTemp,
			},
		}),
		Dir:    inv.r.Job.Workspace,
		Env:    env,
		Output: w,
		OnHost: true,
	})
	outputs, saved, err := f.finish(inv.r.Host, w)
	maps.Copy(state, saved)
	return outputs, errors.Join(runErr, err)
}

// stringEnv is the env context as strings: the variables hero.yml and
// the job's earlier steps set, which a Docker action gets, as on GitHub.
func (r *Runner) stringEnv(ctxs Contexts) map[string]string {
	out := map[string]string{}
	if env, ok := ctxs["env"].(map[string]any); ok {
		for k, v := range env {
			out[k] = text(v)
		}
	}
	return out
}
