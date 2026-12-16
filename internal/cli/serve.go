package cli

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/clickTwice26/heroci/internal/server"
)

func runServe(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("serve")
	configPath := fs.String("config", server.DefaultConfigPath, "path to server.yml")
	check := fs.Bool("check", false, "only validate the configuration, then exit")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	cfg, err := server.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *check {
		fmt.Fprintf(app.Stdout, "%s is valid: %d repository(ies), listening on %s\n", *configPath, len(cfg.Repos), cfg.Listen)
		return nil
	}

	// Plain text logs on stderr: systemd's journal adds timestamps and keeps them.
	logger := slog.New(slog.NewTextHandler(app.Stderr, nil)).With("version", app.Version)
	srv, err := server.New(ctx, cfg, app.Version, logger)
	if err != nil {
		return err
	}
	return srv.Serve(ctx)
}
