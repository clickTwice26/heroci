package cli

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/clickTwice26/heroci/internal/agent"
	"github.com/clickTwice26/heroci/internal/container"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/worker"
)

// runAgent is `hero agent join|run`, on the machine that will run jobs.
func runAgent(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("agent")
	dir := fs.String("dir", defaultAgentDir(), "identity directory: key, certificate, CA")
	fingerprint := fs.String("fingerprint", "", "join: the server CA's fingerprint, as hero agents add printed it")
	workDir := fs.String("work-dir", "", "run: where checkouts go (default: work/ in --dir)")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	switch {
	case len(args) == 3 && args[0] == "join":
		if *fingerprint == "" {
			return errcode.New(errcode.Usage, "give --fingerprint sha256:..., as hero agents add printed it")
		}
		id, err := agent.Join(ctx, *dir, args[1], args[2], *fingerprint)
		if err != nil {
			return err
		}
		fmt.Fprintf(app.Stdout, "joined %s as %s; identity in %s\nNow run: hero agent run (or enable the hero-agent systemd unit)\n", id.URL, id.Name, *dir)
		return nil
	case len(args) == 1 && args[0] == "run":
		if *workDir == "" {
			*workDir = filepath.Join(*dir, "work")
		}
		logger := slog.New(slog.NewTextHandler(app.Stderr, nil)).With("version", app.Version)
		a := &agent.Agent{Dir: *dir, WorkDir: *workDir, Env: worker.SafeEnv(), Grace: 10 * time.Second, Logger: logger}
		if engine, err := container.Detect(os.Getenv, "hero-agent"); err == nil {
			a.Engine = engine
		}
		return a.Run(ctx)
	}
	return errcode.New(errcode.Usage, "use: hero agent join <url> <token> --fingerprint sha256:... | hero agent run")
}

// defaultAgentDir is /var/lib/hero-agent for root (the systemd unit),
// else the user's config dir.
func defaultAgentDir() string {
	if os.Geteuid() == 0 {
		return "/var/lib/hero-agent"
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, "hero", "agent")
	}
	return ".hero-agent"
}
