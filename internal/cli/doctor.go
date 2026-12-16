package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/doctor"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
)

// runDoctor checks that heroci works. On the server (where server.yml
// is) it checks the server's files; with --server it checks the
// connection and asks the server to check itself; elsewhere it checks
// this project.
func runDoctor(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("doctor")
	remote := addRemoteFlags(fs)
	configPath := fs.String("config", "", "check the server whose server.yml this is (default: "+server.DefaultConfigPath+" if it exists)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	var checks []doctor.Check
	_, defaultExists := os.Stat(server.DefaultConfigPath)
	switch {
	case *configPath != "":
		checks = server.Doctor(ctx, *configPath)
	case remote.server == "" && defaultExists == nil:
		checks = server.Doctor(ctx, server.DefaultConfigPath)
	case firstNonEmpty(remote.server, app.env("HERO_SERVER")) != "":
		checks = remoteDoctor(ctx, app, remote)
	default:
		checks = projectDoctor(ctx, app)
	}

	if remote.json {
		if err := writeJSON(app, checks); err != nil {
			return err
		}
	} else {
		printChecks(app, checks)
	}
	if doctor.Failed(checks) {
		return errcode.New(errcode.RunFailed, "some checks failed")
	}
	return nil
}

func remoteDoctor(ctx context.Context, app *App, remote *remoteFlags) []doctor.Check {
	client, err := remote.connect(ctx, app)
	if err != nil {
		return []doctor.Check{doctor.Failf("connection", "check that `ssh <server>` works without a password, and see docs/cli.md", "%v", err)}
	}
	defer func() { _ = client.Close() }()
	var hello server.Hello
	checks := []doctor.Check{doctor.Okf("connection", "connected")}
	if err := client.Call(ctx, "hello", nil, &hello); err == nil {
		if hello.Version == app.Version {
			checks = append(checks, doctor.Okf("versions", "hero %s here and on the server", app.Version))
		} else {
			checks = append(checks, doctor.Warnf("versions", "run the same hero version on both sides (hero upgrade)", "hero %s here, %s on the server", app.Version, hello.Version))
		}
	}
	var server []doctor.Check
	err = client.Call(ctx, "doctor", nil, &server)
	if code, _ := errcode.Of(err); code == errcode.UnsupportedRequest {
		return append(checks, doctor.Warnf("server checks", "upgrade hero on the server", "the server's hero is too old to check itself"))
	}
	if err != nil {
		return append(checks, doctor.Failf("server checks", "", "%v", err))
	}
	return append(checks, server...)
}

func projectDoctor(ctx context.Context, app *App) []doctor.Check {
	checks := []doctor.Check{doctor.Git(ctx)}
	f, err := app.loadConfig(config.FileName)
	var invalid *config.InvalidError
	switch {
	case err == nil:
		checks = append(checks, doctor.Okf("hero.yml", "valid: %d job(s)", len(f.Jobs)))
	case errors.As(err, &invalid):
		checks = append(checks, doctor.Failf("hero.yml", "hero validate shows each problem with its line", "%d problem(s)", len(invalid.Problems)))
	default:
		checks = append(checks, doctor.Warnf("hero.yml", "create one: see hero docs --print cli", "%v", err))
	}
	return append(checks, doctor.Okf("server", "none given: pass --server user@host (or set HERO_SERVER) to check the server too"))
}

func printChecks(app *App, checks []doctor.Check) {
	marks := map[doctor.Status]string{doctor.OK: "✓", doctor.Warn: "!", doctor.Fail: "✗"}
	for _, c := range checks {
		fmt.Fprintf(app.Stdout, "%s %-14s %s\n", marks[c.Status], c.Name, c.Detail)
		if c.Fix != "" && c.Status != doctor.OK {
			fmt.Fprintf(app.Stdout, "  %-14s → %s\n", "", c.Fix)
		}
	}
}
