package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/view"
)

// runApprove is `hero approve <run>`: let a waiting deploy go ahead.
func runApprove(ctx context.Context, app *App, args []string) error {
	return decideApproval(ctx, app, "approve", true, args)
}

// runReject is `hero reject <run>`: stop a waiting deploy; the run fails.
func runReject(ctx context.Context, app *App, args []string) error {
	return decideApproval(ctx, app, "reject", false, args)
}

func decideApproval(ctx context.Context, app *App, cmd string, approve bool, args []string) error {
	fs := app.newFlags(cmd)
	remote := addRemoteFlags(fs)
	env := fs.String("env", "", "environment, when the run waits for more than one")
	reason := fs.String("reason", "", "why, in a few words; recorded with the decision")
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
	var a store.Approval
	if err := client.Call(ctx, "approvals.decide", server.DecideParams{Run: id, Env: *env, Approve: approve, Reason: *reason}, &a); err != nil {
		return err
	}
	if remote.json {
		return writeJSON(app, a)
	}
	fmt.Fprintf(app.Stdout, "deploy of run %d to %s %s\n", a.RunID, a.Env, a.State)
	return nil
}

// runApprovals is `hero approvals`: what is waiting for a decision.
func runApprovals(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("approvals")
	remote := addRemoteFlags(fs)
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	var list []store.Approval
	if err := client.Call(ctx, "approvals.list", server.ApprovalsParams{}, &list); err != nil {
		return err
	}
	if remote.json {
		return writeJSON(app, list)
	}
	if len(list) == 0 {
		fmt.Fprintln(app.Stdout, "nothing is waiting for approval")
		return nil
	}
	for _, a := range list {
		waiting := time.Since(time.UnixMilli(a.RequestedAt)).Round(time.Minute)
		fmt.Fprintf(app.Stdout, "run %-6d %-20s %-12s %s  waiting %s\n", a.RunID, a.Repo, a.Env, view.ShortSHA(a.SHA), waiting)
	}
	fmt.Fprintln(app.Stdout, "\nDecide with: hero approve <run> [--env E]  or  hero reject <run> --reason ...")
	return nil
}
