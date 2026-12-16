package cli

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/secrets"
	"github.com/clickTwice26/heroci/internal/workspace"
)

func runRun(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("run")
	file := fileFlag(fs)
	parallel := fs.Int("parallel", 0, "most jobs to run at once (default: number of CPUs)")
	asJSON := fs.Bool("json", false, "print the result as JSON on stdout (logs go to stderr)")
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
		return r.run(ctx, app, fs.Args())
	}

	plan, err := app.buildPlan(*file, fs.Args())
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
