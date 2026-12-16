package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/secrets"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// runSecrets manages the secrets of a repository on the server. Values go
// in through stdin, never the command line (which other users can see in
// ps and which shells keep in their history), and never come back out.
func runSecrets(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("secrets")
	remote := addRemoteFlags(fs)
	repoFlag := fs.String("repo", "", "repository as owner/name (default: from the origin remote)")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		args = []string{"list"}
	}
	action, rest := args[0], args[1:]
	repo := firstNonEmpty(*repoFlag, workspace.OriginRepo(ctx, app.Dir))

	var p server.SecretParams
	switch {
	case action == "list" && len(rest) == 0:
		p = server.SecretParams{Repo: repo} // "" lists every repository
	case (action == "set" || action == "rm") && len(rest) == 1:
		if repo == "" {
			return errcode.New(errcode.Usage, "cannot tell which repository: pass --repo owner/name")
		}
		p = server.SecretParams{Repo: repo, Name: rest[0]}
	default:
		return errcode.New(errcode.Usage, "use: hero secrets list | set NAME | rm NAME (the value of set is read from stdin)")
	}
	if action == "set" {
		if p.Value, err = readSecret(app, p.Name); err != nil {
			return err
		}
	}

	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	switch action {
	case "set":
		if err := client.Call(ctx, "secrets.set", p, nil); err != nil {
			return err
		}
		fmt.Fprintf(app.Stdout, "secret %s of %s set\n", p.Name, p.Repo)
		return nil
	case "rm":
		var res server.SecretDeleted
		if err := client.Call(ctx, "secrets.delete", p, &res); err != nil {
			return err
		}
		if !res.Deleted {
			return errcode.New(errcode.Usage, "%s has no secret %s", p.Repo, p.Name)
		}
		fmt.Fprintf(app.Stdout, "secret %s of %s removed\n", p.Name, p.Repo)
		return nil
	}
	var list []store.SecretInfo
	if err := client.Call(ctx, "secrets.list", p, &list); err != nil {
		return err
	}
	return printSecrets(app, list, remote.json)
}

// readSecret reads a value from stdin, up to EOF. One trailing newline,
// added by echo or a here-string, is not part of the value.
func readSecret(app *App, name string) (string, error) {
	if f, ok := app.Stdin.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			fmt.Fprintf(app.Stderr, "Paste the value of %s, then press Enter and Ctrl-D:\n", name)
		}
	}
	data, err := io.ReadAll(io.LimitReader(app.Stdin, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read the value from stdin: %w", err)
	}
	value := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if value == "" {
		return "", errcode.New(errcode.Usage, "no value on stdin; for example: hero secrets set %s < value.txt", name)
	}
	return value, nil
}

func printSecrets(app *App, list []store.SecretInfo, asJSON bool) error {
	if asJSON {
		return writeJSON(app, list)
	}
	if len(list) == 0 {
		fmt.Fprintln(app.Stdout, "no secrets set")
		return nil
	}
	w := tabwriter.NewWriter(app.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "REPO\tNAME\tUPDATED\tBY")
	for _, s := range list {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", s.Repo, s.Name, time.UnixMilli(s.UpdatedAt).Format(time.DateTime), s.UpdatedBy)
	}
	return w.Flush()
}

// runKeygen creates the key that seals secrets on the server.
func runKeygen(_ context.Context, app *App, args []string) error {
	fs := app.newFlags("keygen")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return errcode.New(errcode.Usage, "give the file to create, for example: sudo hero keygen /etc/hero/secrets.key")
	}
	if err := secrets.GenerateKeyFile(args[0]); err != nil {
		return err
	}
	fmt.Fprintf(app.Stdout, "created %s (mode 600). Make hero its owner (chown hero: %s) and keep a copy somewhere safe:\nwithout it, stored secrets cannot be read.\n", args[0], args[0])
	return nil
}
