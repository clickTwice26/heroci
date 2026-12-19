package actions

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

// composite runs the steps of a composite action. Its run: steps see
// ${{ inputs.x }}, not INPUT_X, as on GitHub; each step has its own
// $GITHUB_OUTPUT, and the action's outputs are read from its steps.
func (inv *invocation) composite(ctx context.Context) (Result, error) {
	steps := map[string]any{}
	var res Result
	var failed error
	for i, s := range inv.action.Runs.Steps {
		if s == nil {
			continue
		}
		ctxs := inv.r.contexts(inv.env, inv.inputs, steps)
		ctxs["github"] = withActionPath(inv.r.Job.Github, inv.action.Dir)
		name := cmp.Or(s.Name, s.ID, firstLine(s.Run), s.Uses, fmt.Sprintf("step %d", i+1))
		run, err := Condition(s.If, ctxs, statusFuncs(failed != nil))
		if err != nil {
			return res, fmt.Errorf("%s: if: %w", name, err)
		}
		if !run {
			continue
		}
		inv.r.Host.Printf("  ▷ %s", name)
		outputs, posts, err := inv.compositeStep(ctx, s, ctxs)
		res.Posts = append(res.Posts, posts...)
		if s.ID != "" {
			steps[s.ID] = stepContext(outputs, err)
		}
		if err != nil {
			allowed, cerr := Condition(cmp.Or(s.ContinueOnError, "false"), ctxs, nil)
			if cerr != nil || !allowed {
				failed = errors.Join(failed, fmt.Errorf("%s: %w", name, err))
				continue
			}
			inv.r.Host.Printf("  ! %s failed, allowed: %v", name, err)
		}
	}
	if failed != nil {
		return res, failed
	}
	ctxs := inv.r.contexts(inv.env, inv.inputs, steps)
	res.Outputs = map[string]string{}
	for name, out := range inv.action.Outputs {
		if out == nil {
			continue
		}
		v, err := Interpolate(out.Value, ctxs, nil)
		if err != nil {
			return res, fmt.Errorf("output %s: %w", name, err)
		}
		res.Outputs[name] = v
	}
	return res, nil
}

func (inv *invocation) compositeStep(ctx context.Context, s *CompositeStep, ctxs Contexts) (map[string]string, []func(context.Context, bool) error, error) {
	if s.Uses != "" {
		res, err := inv.r.invoke(ctx, inv.depth+1, Step{ID: s.ID, Name: s.Name, Uses: s.Uses, With: s.With, Env: s.Env}, ctxs)
		return res.Outputs, res.Posts, err
	}
	env, err := interpolateMap(s.Env, ctxs)
	if err != nil {
		return nil, nil, fmt.Errorf("env: %w", err)
	}
	script, err := Interpolate(s.Run, ctxs, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("run: %w", err)
	}
	dir, err := Interpolate(s.WorkingDir, ctxs, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("working-directory: %w", err)
	}
	f, err := inv.r.newFiles()
	if err != nil {
		return nil, nil, err
	}
	argv, err := shellArgv(s.Shell, f.dir, script)
	if err != nil {
		return nil, nil, err
	}
	w := newCommandWriter(inv.r.Host.Output(), inv.r.Host.Mask)
	runErr := inv.r.Host.Run(ctx, Process{
		Argv:   argv,
		Dir:    inv.r.dir(dir),
		Env:    inv.processEnv(f, env),
		Output: w,
	})
	outputs, _, err := f.finish(inv.r.Host, w)
	return outputs, nil, errors.Join(runErr, err)
}

// dir is a working directory relative to the workspace.
func (r *Runner) dir(rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(r.Job.Workspace, rel)
}

// shellArgv writes script to a file in dir and returns the command that
// runs it, for a run: step's shell:, as GitHub runs them.
func shellArgv(shell, dir, script string) ([]string, error) {
	ext, argv := ".sh", []string(nil)
	switch shell {
	case "bash":
		argv = []string{"bash", "--noprofile", "--norc", "-eo", "pipefail", "{0}"}
	case "sh":
		argv = []string{"sh", "-e", "{0}"}
	case "python":
		ext, argv = ".py", []string{"python3", "{0}"}
	case "pwsh", "powershell":
		ext, argv = ".ps1", []string{shell, "-command", ". '{0}'"}
	case "cmd":
		ext, argv = ".cmd", []string{"cmd", "/D", "/E:ON", "/V:OFF", "/S", "/C", `CALL "{0}"`}
	case "":
		return nil, fmt.Errorf("a run: step of a composite action needs a shell (shell: bash)")
	default:
		if !strings.Contains(shell, "{0}") {
			return nil, fmt.Errorf("shell %q: a custom shell needs {0}, where the script's file goes", shell)
		}
		argv = strings.Fields(shell)
	}
	file := filepath.Join(dir, "script"+ext)
	if err := os.WriteFile(file, []byte(script), 0o644); err != nil { //nolint:gosec // read by the job's container
		return nil, err
	}
	for i, a := range argv {
		argv[i] = strings.ReplaceAll(a, "{0}", file)
	}
	return argv, nil
}

// statusFuncs are success(), failure(), always() and cancelled() after
// steps that did or did not fail.
func statusFuncs(failed bool) Funcs {
	value := func(v bool) func([]any) (any, error) { return func([]any) (any, error) { return v, nil } }
	return Funcs{"success": value(!failed), "failure": value(failed), "always": value(true), "cancelled": value(false)}
}

func withActionPath(github map[string]any, dir string) map[string]any {
	g := maps.Clone(github)
	if g == nil {
		g = map[string]any{}
	}
	g["action_path"] = dir
	return g
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}
