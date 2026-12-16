package cli

import (
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/clickTwice26/heroci/internal/backup"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
)

// runBackup writes a backup of the server it runs on. hero serve may keep
// running: the database is copied from a read-only snapshot.
func runBackup(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("backup")
	configPath := fs.String("config", server.DefaultConfigPath, "path to server.yml")
	out := fs.String("out", "", "file to write (default: <data_dir>/backups/hero-<time>.tar.gz)")
	withKeys := fs.Bool("include-keys", false, "also back up the secrets key, webhook secrets and GitHub key (keep such a backup as safe as the keys)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	data, err := os.ReadFile(*configPath)
	if err != nil {
		return errcode.Wrap(errcode.ServerConfig, err, "read %s", *configPath)
	}
	cfg, err := server.ParseLoose(data)
	if err != nil {
		return err
	}
	src := backup.Source{
		DBPath: filepath.Join(cfg.DataDir, "hero.db"), ConfigPath: *configPath,
		HeroVersion: app.Version, TempDir: cfg.DataDir,
	}
	if *withKeys {
		for _, f := range cfg.KeyFiles() {
			if _, err := os.Stat(f); err == nil { //nolint:gosec // files the operator.s server.yml names
				src.KeyFiles = append(src.KeyFiles, f)
			}
		}
	}
	if *out == "" {
		*out = filepath.Join(cfg.DataDir, "backups", "hero-"+time.Now().UTC().Format("20060102T150405Z")+".tar.gz")
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o750); err != nil {
		return err
	}
	return writeBackup(ctx, app, src, *out, cfg)
}

// writeBackup writes to a temporary file and renames it, so a backup that
// exists is a complete one.
func writeBackup(ctx context.Context, app *App, src backup.Source, out string, cfg *server.Config) error {
	tmp := out + ".partial"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // the path the operator chose
	if err != nil {
		return fmt.Errorf("create %s: %w", out, err)
	}
	m, err := backup.Create(ctx, src, f)
	if syncErr := f.Sync(); err == nil {
		err = syncErr
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp, out)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	fmt.Fprintf(app.Stdout, "backup written to %s (database schema %d, %d file(s))\n", out, m.Schema, len(m.Files))
	if len(src.KeyFiles) == 0 {
		fmt.Fprintf(app.Stdout, "Key files are not in it. On a new server you also need: %v\n", cfg.KeyFiles())
	}
	return nil
}

// runRestore puts a backup in place. hero serve must be stopped.
func runRestore(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("restore")
	configPath := fs.String("config", server.DefaultConfigPath, "where server.yml is, or goes if it does not exist yet")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return errcode.New(errcode.Usage, "give the backup file, for example: sudo hero restore hero-20261216.tar.gz")
	}
	archive := args[0]

	// The data directory comes from the config already here, or else from
	// the one in the backup, which restore is about to put here.
	data, err := os.ReadFile(*configPath)
	if errors.Is(err, iofs.ErrNotExist) {
		data, err = backup.ReadConfig(archive)
	}
	if err != nil {
		return err
	}
	cfg, err := server.ParseLoose(data)
	if err != nil {
		return err
	}

	r, err := backup.Restore(ctx, archive, backup.Target{
		DBPath:     filepath.Join(cfg.DataDir, "hero.db"),
		ConfigPath: *configPath,
		Running:    func() bool { return serverRunning(server.SocketPath(cfg.DataDir)) },
		KeyPaths: func() ([]string, error) {
			data, err := os.ReadFile(*configPath)
			if err != nil {
				return nil, err
			}
			placed, err := server.ParseLoose(data)
			if err != nil {
				return nil, err
			}
			return placed.KeyFiles(), nil
		},
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(app.Stdout, "restored the database from %s (made %s by hero %s)\n", archive, r.Manifest.CreatedAt.Format(time.DateTime), r.Manifest.HeroVersion)
	if r.OldDB != "" {
		fmt.Fprintf(app.Stdout, "the previous database is kept at %s\n", r.OldDB)
	}
	for _, line := range append([]string{r.Config}, r.Keys...) {
		fmt.Fprintln(app.Stdout, line)
	}
	fmt.Fprintln(app.Stdout, "Next: hero doctor, then sudo systemctl start hero")
	return nil
}

// serverRunning reports whether hero serve answers on its control socket.
func serverRunning(socket string) bool {
	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
