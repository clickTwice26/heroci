package cli

import (
	"context"
	"fmt"

	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/view"
)

func runRerun(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("rerun")
	remote := addRemoteFlags(fs)
	follow := fs.Bool("f", false, "follow the new run's log until it finishes, and exit 1 if it did not succeed")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	id, err := parseRunID(args)
	if err != nil {
		return err
	}

	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	var run store.Run
	if err := client.Call(ctx, "runs.rerun", server.RunID{ID: id}, &run); err != nil {
		return err
	}
	switch {
	case remote.json && !*follow:
		return writeJSON(app, run)
	case !remote.json:
		fmt.Fprintf(app.Stdout, "queued run %d (rerun of %d: %s %s@%s)\n", run.ID, id, run.Repo, run.Ref, view.ShortSHA(run.SHA))
	}
	if !*follow {
		return nil
	}
	final, err := streamLogs(ctx, app, client, server.LogsParams{ID: run.ID, Follow: true}, remote.json)
	if err != nil {
		return err
	}
	return runOutcome(final)
}
