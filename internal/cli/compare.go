package cli

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/view"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// runCompare shows heroci's runs next to GitHub Actions' results on the
// same commits, for deciding when to switch over (see shadow mode).
func runCompare(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("compare")
	remote := addRemoteFlags(fs)
	repoFlag := fs.String("repo", "", "repository as owner/name (default: from the origin remote)")
	limit := fs.Int("limit", 10, "how many recent commits (at most 50)")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(args) > 0 {
		return errcode.New(errcode.Usage, "hero compare takes no arguments; use --repo and --limit")
	}
	repo := firstNonEmpty(*repoFlag, workspace.OriginRepo(ctx, app.Dir))
	if repo == "" {
		return errcode.New(errcode.Usage, "cannot tell which repository: pass --repo owner/name")
	}

	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	var rows []server.Comparison
	if err := client.Call(ctx, "runs.compare", server.CompareParams{Repo: repo, Limit: *limit}, &rows); err != nil {
		return err
	}
	if remote.json {
		return writeJSON(app, rows)
	}
	if len(rows) == 0 {
		fmt.Fprintf(app.Stdout, "heroci has no runs of %s yet\n", repo)
		return nil
	}
	return printComparison(app, rows)
}

func printComparison(app *App, rows []server.Comparison) error {
	now := time.Now()
	w := tabwriter.NewWriter(app.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "COMMIT\tREF\tHEROCI\tTOOK\tGITHUB ACTIONS\tTOOK\tSAME")
	agree, differ := 0, 0
	for _, c := range rows {
		gh, ghTook := c.GitHub.State, "-"
		if len(c.GitHub.Failed) > 0 {
			gh += " (" + strings.Join(c.GitHub.Failed, ", ") + ")"
		}
		if c.GitHub.Seconds > 0 {
			ghTook = (time.Duration(c.GitHub.Seconds) * time.Second).String()
		}
		same := map[string]string{"yes": "yes", "no": "NO", "": "-"}[c.Agree]
		switch c.Agree {
		case "yes":
			agree++
		case "no":
			differ++
		}
		fmt.Fprintf(w, "%s\t%s\t#%d %s\t%s\t%s\t%s\t%s\n", view.ShortSHA(c.SHA), c.Ref, c.Hero.ID, c.Hero.State, view.Took(c.Hero, now), gh, ghTook, same)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	for _, c := range rows {
		if c.GitHub.Error != "" {
			fmt.Fprintf(app.Stderr, "%s: could not read GitHub Actions' result: %s\n", view.ShortSHA(c.SHA), c.GitHub.Error)
		}
	}
	fmt.Fprintf(app.Stdout, "\n%d commit(s) agree, %d differ.", agree, differ)
	if differ > 0 {
		fmt.Fprint(app.Stdout, " Look at a run with `hero logs <run>`.")
	}
	fmt.Fprintln(app.Stdout)
	return nil
}
