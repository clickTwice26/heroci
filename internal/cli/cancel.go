package cli

import (
	"context"
	"fmt"

	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

func runCancel(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("cancel")
	remote := addRemoteFlags(fs)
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
	if err := client.Call(ctx, "runs.cancel", server.RunID{ID: id}, &run); err != nil {
		return err
	}
	if remote.json {
		return writeJSON(app, run)
	}
	if run.State == state.Cancelled {
		fmt.Fprintf(app.Stdout, "run %d cancelled\n", id)
	} else {
		// Its steps are still being stopped (they get a grace period).
		fmt.Fprintf(app.Stdout, "run %d is stopping (now %s); check with `hero status %d`\n", id, run.State, id)
	}
	return nil
}
