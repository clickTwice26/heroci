package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/secrets"
	"github.com/clickTwice26/heroci/internal/workspace"
)

func runRun(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("run")
	file := fileFlag(fs)
	parallel := fs.Int("parallel", 0, "most jobs to run at once (default: number of CPUs)")
	asJSON := fs.Bool("json", false, "print the result as JSON on stdout (logs go to stderr)")
	var inputs listFlag
	fs.Var(&inputs, "input", "`name=value` for one of hero.yml's on.manual.inputs; repeat for more")
	noSkip := fs.Bool("no-skip", false, "run steps with `inputs:` even when their inputs are unchanged")
	remote := fs.Bool("remote", false, "run on the server instead of this machine, for the commit the branch points to there")
	var r remoteRun
	fs.StringVar(&r.remote.server, "server", "", "with --remote: server to use, as for `hero status` (default $HERO_SERVER)")
	fs.StringVar(&r.repo, "repo", "", "with --remote: repository as owner/name (default: from the origin remote)")
	fs.StringVar(&r.branch, "branch", "", "with --remote: branch to run (default: the checked-out branch)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *remote {
		r.remote.json = *asJSON
		r.inputs = inputs
		return r.run(ctx, app, fs.Args())
	}

	f, err := app.loadConfig(*file)
	if err != nil {
		return err
	}
	given, err := pipeline.ParseInputs(inputs)
	if err != nil {
		return err
	}
	resolved, err := pipeline.ResolveInputs(f, pipeline.EventManual, given)
	if err != nil {
		return err
	}
	plan, err := pipeline.Build(f, fs.Args())
	if err != nil {
		return err
	}

	// With --json, stdout holds only the JSON result so tools can parse it.
	logOut := app.Stdout
	if *asJSON {
		logOut = app.Stderr
	}
	// Locally, secrets are your own environment; they are masked all the same.
	env := os.Environ()
	values := runner.SecretsFromEnv(plan, env)
	log := runner.NewLog(logOut)
	log.Mask(secrets.NewMasker(slices.Collect(maps.Values(values))).Mask)
	result := runner.Run(ctx, plan, runner.Options{
		Dir:      app.Dir,
		Env:      env,
		Info:     workspace.Detect(ctx, app.Dir),
		Event:    "manual",
		Parallel: *parallel,
		Log:      log,
		Secrets:  values,
		SkipDir:  localSkipDir(app.Dir, *noSkip),
		// Actions are shared by every checkout on this computer.
		ActionsDir: localCacheDir("actions"),
		Inputs:     resolved,
	})

	if *asJSON {
		_ = writeJSON(app, result)
	} else {
		printSummary(logOut, result)
	}
	if !result.OK() {
		return errcode.New(errcode.RunFailed, "pipeline failed")
	}
	return nil
}

func printSummary(w io.Writer, result runner.Result) {
	fmt.Fprintln(w, "\nSummary")
	for _, job := range result.Jobs {
		status := string(job.Status)
		if job.Allowed {
			status += " (allowed)"
		}
		fmt.Fprintf(w, "  %s %-24s %s\n", symbol(job.Status), job.ID, status)
	}
	fmt.Fprintf(w, "Finished in %s\n", result.Duration.Round(time.Millisecond))
}

func symbol(s runner.Status) string {
	switch s {
	case runner.Success:
		return "✓"
	case runner.Failed:
		return "✗"
	case runner.Cancelled:
		return "■"
	default:
		return "-"
	}
}

// localSkipDir is where `hero run` keeps step fingerprints: in the user's
// cache directory, one folder per checkout. "" turns skipping off.
// localCacheDir is a folder of hero's in the user's cache folder, or ""
// when there is none.
func localCacheDir(name string) string {
	cache, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(cache, "hero", name)
}

func localSkipDir(dir string, off bool) string {
	cache, err := os.UserCacheDir()
	if off || err != nil {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(cache, "hero", "skip", hex.EncodeToString(sum[:8]))
}
