package cli

import (
	"context"
	"fmt"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/view"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// remoteRun is `hero run --remote`: run the pipeline on the server for the
// commit a branch points to there, and follow its log.
type remoteRun struct {
	remote remoteFlags
	repo   string   // default: from the origin remote
	branch string   // default: the checked-out branch
	inputs []string // --input name=value
}

func (r remoteRun) run(ctx context.Context, app *App, jobs []string) error {
	if len(jobs) > 0 {
		return errcode.New(errcode.Usage, "--remote runs the whole pipeline; selecting jobs is only possible locally")
	}
	local := workspace.Detect(ctx, app.Dir)
	repo := firstNonEmpty(r.repo, workspace.OriginRepo(ctx, app.Dir))
	branch := firstNonEmpty(r.branch, local.Branch)
	if repo == "" || branch == "" {
		return errcode.New(errcode.Usage, "cannot tell which repository and branch to run: pass --repo owner/name and --branch name")
	}

	inputs, err := pipeline.ParseInputs(r.inputs)
	if err != nil {
		return err
	}

	client, err := r.remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	var run store.Run
	if err := client.Call(ctx, "runs.trigger", server.TriggerParams{Repo: repo, Branch: branch, Inputs: inputs}, &run); err != nil {
		return err
	}

	if !r.remote.json {
		fmt.Fprintf(app.Stderr, "queued run %d: %s %s@%s\n", run.ID, run.Repo, run.Ref, view.ShortSHA(run.SHA))
		if r.branch == "" && local.SHA != "" && local.SHA != run.SHA {
			fmt.Fprintf(app.Stderr, "note: your checkout is at %s, but the server has %s for %s; push to run your latest commit\n",
				local.ShortSHA, view.ShortSHA(run.SHA), branch)
		}
		fmt.Fprintf(app.Stderr, "following its log; Ctrl-C stops watching, not the run\n\n")
	}
	final, err := streamLogs(ctx, app, client, server.LogsParams{ID: run.ID, Follow: true}, r.remote.json)
	if err != nil {
		return err
	}
	return runOutcome(final)
}
