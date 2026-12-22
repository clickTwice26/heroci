package cli

import (
	"context"
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/view"
)

func runStatus(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("status")
	remote := addRemoteFlags(fs)
	repo := fs.String("repo", "", "only runs of this repository (owner/name)")
	limit := fs.Int("limit", 20, "how many runs to list")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(args) > 0 {
		return showRun(ctx, app, remote, args)
	}

	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	var runs []store.Run
	if err := client.Call(ctx, "runs.list", store.RunFilter{Repo: *repo, Limit: *limit}, &runs); err != nil {
		return err
	}
	if remote.json {
		return writeJSON(app, runs)
	}
	if len(runs) == 0 {
		fmt.Fprintln(app.Stdout, "no runs yet")
		return nil
	}
	now := time.Now()
	w := tabwriter.NewWriter(app.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "RUN\tSTATE\tREPO\tREF\tCOMMIT\tCREATED\tTOOK")
	for _, r := range runs {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, r.State, r.Repo, r.Ref, view.ShortSHA(r.SHA), view.Ago(r.CreatedAt, now), view.Took(r, now))
	}
	return w.Flush()
}

// showRun prints one run and its history.
func showRun(ctx context.Context, app *App, remote *remoteFlags, args []string) error {
	id, err := parseRunID(args)
	if err != nil {
		return err
	}
	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	var d server.RunDetail
	if err := client.Call(ctx, "runs.get", server.RunID{ID: id}, &d); err != nil {
		return err
	}
	if remote.json {
		return writeJSON(app, d)
	}

	r, now := d.Run, time.Now()
	w := tabwriter.NewWriter(app.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "run %d\t%s\n", r.ID, r.State)
	fmt.Fprintf(w, "repo\t%s\n", r.Repo)
	fmt.Fprintf(w, "commit\t%s @ %s (%s)\n", r.Ref, view.ShortSHA(r.SHA), r.Event)
	if r.Parent != 0 {
		fmt.Fprintf(w, "after\trun %d (on.after)\n", r.Parent)
	}
	fmt.Fprintf(w, "attempt\t%d\n", r.Attempt)
	if r.StartedAt != 0 {
		fmt.Fprintf(w, "started\t%s (%s)\n", clock(r.StartedAt), view.Ago(r.StartedAt, now))
		fmt.Fprintf(w, "took\t%s\n", view.Took(r, now))
	}
	if r.Error != "" {
		fmt.Fprintf(w, "error\t%s\n", r.Error)
	}
	fmt.Fprintln(w, "\nhistory")
	for _, t := range d.Transitions {
		from := string(t.From)
		if from == "" {
			from = "new"
		}
		fmt.Fprintf(w, "  %s\t%s → %s\t%s\t%s\n", clock(t.At), from, t.To, t.Actor, t.Reason)
	}
	if len(d.Approvals) > 0 {
		fmt.Fprintln(w, "\napprovals")
		for _, a := range d.Approvals {
			who := a.DecidedBy
			if a.State == store.ApprovalPending {
				who = fmt.Sprintf("hero approve %d --env %s", r.ID, a.Env)
			}
			fmt.Fprintf(w, "  %s\t%s\t%s\t%s\n", a.Env, a.State, who, a.Reason)
		}
	}
	return w.Flush()
}
