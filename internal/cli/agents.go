package cli

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/view"
)

// runAgents is `hero agents [list | add NAME --labels a,b | revoke NAME]`,
// run against the server.
func runAgents(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("agents")
	remote := addRemoteFlags(fs)
	labels := fs.String("labels", "", "add: the agent's labels, comma-separated, e.g. linux,arm64,gpu")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		args = []string{"list"}
	}
	valid := (args[0] == "list" && len(args) == 1) || ((args[0] == "add" || args[0] == "revoke") && len(args) == 2)
	if !valid {
		return errcode.New(errcode.Usage, "use: hero agents [list] | add NAME --labels a,b | revoke NAME")
	}
	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	switch args[0] {
	case "add":
		var added server.AgentAdded
		p := server.AgentParams{Name: args[1], Labels: splitList(*labels)}
		if err := client.Call(ctx, "agents.add", p, &added); err != nil {
			return err
		}
		if remote.json {
			return writeJSON(app, added)
		}
		fmt.Fprintf(app.Stdout, "Agent %s added with labels %v. On its machine, within 24 hours, run:\n\n", added.Name, added.Labels)
		fmt.Fprintf(app.Stdout, "  hero agent join %s %s --fingerprint %s\n  hero agent run\n\n", added.URL, added.Token, added.Fingerprint)
		fmt.Fprintln(app.Stdout, "The token works once. Keep it out of shared logs.")
		return nil
	case "revoke":
		if err := client.Call(ctx, "agents.revoke", server.AgentParams{Name: args[1]}, nil); err != nil {
			return err
		}
		fmt.Fprintf(app.Stdout, "agent %s revoked: it can no longer connect\n", args[1])
		return nil
	}
	var list []store.Agent
	if err := client.Call(ctx, "agents.list", nil, &list); err != nil {
		return err
	}
	if remote.json {
		return writeJSON(app, list)
	}
	if len(list) == 0 {
		fmt.Fprintln(app.Stdout, "no agents; add one with: hero agents add NAME --labels linux,arm64")
		return nil
	}
	w := tabwriter.NewWriter(app.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tSTATE\tLABELS\tLAST SEEN")
	for _, a := range list {
		seen := "never"
		if a.LastSeen > 0 {
			seen = view.Ago(a.LastSeen, time.Now())
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", a.Name, a.State, strings.Join(a.Labels, ","), seen)
	}
	return w.Flush()
}

func splitList(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
