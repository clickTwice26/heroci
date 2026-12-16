package cli

import (
	"context"
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/workspace"
)

func runDeploys(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("deploys")
	remote := addRemoteFlags(fs)
	var f store.DeployFilter
	fs.StringVar(&f.Repo, "repo", "", "only this repository (owner/name)")
	fs.StringVar(&f.Env, "env", "", "only this environment")
	fs.IntVar(&f.Limit, "limit", 20, "how many deploys to list")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	var deploys []store.Deploy
	if err := client.Call(ctx, "deploys.list", f, &deploys); err != nil {
		return err
	}
	if remote.json {
		return writeJSON(app, deploys)
	}
	if len(deploys) == 0 {
		fmt.Fprintln(app.Stdout, "no deploys yet")
		return nil
	}
	now := time.Now()
	w := tabwriter.NewWriter(app.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "DEPLOY\tENV\tSTATE\tREPO\tCOMMIT\tRUN\tWHEN\tNOTE")
	for _, d := range deploys {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n", d.ID, d.Env, d.State, d.Repo, shortSHA(d.SHA), d.RunID, ago(d.CreatedAt, now), d.Error)
	}
	return w.Flush()
}

func runEnvs(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("envs")
	remote := addRemoteFlags(fs)
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	var envs []store.Environment
	if err := client.Call(ctx, "environments.list", nil, &envs); err != nil {
		return err
	}
	if remote.json {
		return writeJSON(app, envs)
	}
	if len(envs) == 0 {
		fmt.Fprintln(app.Stdout, "no environments yet: they appear after their first deploy")
		return nil
	}
	w := tabwriter.NewWriter(app.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "REPO\tENV\tLIVE\tLAST GOOD\tSTATUS")
	for _, e := range envs {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", e.Repo, e.Env, orDash(e.CurrentRelease), orDash(e.LastGoodRelease), envStatus(e))
	}
	return w.Flush()
}

func envStatus(e store.Environment) string {
	switch {
	case e.Frozen:
		return "frozen: " + e.FrozenReason
	case e.CurrentRelease != "" && e.CurrentRelease != e.LastGoodRelease:
		return "LIVE RELEASE FAILED ITS HEALTH CHECK"
	case e.FailuresInRow > 0:
		return fmt.Sprintf("%d failed deploy(s) in a row", e.FailuresInRow)
	}
	return "ok"
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// runFreeze is both `hero freeze` and `hero unfreeze`.
func runFreeze(freeze bool) func(context.Context, *App, []string) error {
	return func(ctx context.Context, app *App, args []string) error {
		name := map[bool]string{true: "freeze", false: "unfreeze"}[freeze]
		fs := app.newFlags(name)
		remote := addRemoteFlags(fs)
		repo := fs.String("repo", "", "repository as owner/name (default: from the origin remote)")
		reason := ""
		if freeze {
			fs.StringVar(&reason, "reason", "", "why, shown to anyone whose deploy is blocked")
		}
		args, err := parseArgs(fs, args)
		if err != nil {
			return err
		}
		if len(args) != 1 {
			return errcode.New(errcode.Usage, "give one environment, for example: hero %s production", name)
		}
		p := server.EnvParams{Repo: firstNonEmpty(*repo, workspace.OriginRepo(ctx, app.Dir)), Env: args[0], Reason: reason}
		if p.Repo == "" {
			return errcode.New(errcode.Usage, "cannot tell which repository: pass --repo owner/name")
		}

		client, err := remote.connect(ctx, app)
		if err != nil {
			return err
		}
		defer func() { _ = client.Close() }()
		var env store.Environment
		if err := client.Call(ctx, "environments."+name, p, &env); err != nil {
			return err
		}
		if remote.json {
			return writeJSON(app, env)
		}
		if freeze {
			fmt.Fprintf(app.Stdout, "%s %s is frozen: no deploys until `hero unfreeze %s`\n", p.Repo, p.Env, p.Env)
		} else {
			fmt.Fprintf(app.Stdout, "%s %s accepts deploys again\n", p.Repo, p.Env)
		}
		return nil
	}
}
