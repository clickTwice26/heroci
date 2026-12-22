package server

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/clickTwice26/heroci/internal/doctor"
	"github.com/clickTwice26/heroci/internal/secrets"
	"github.com/clickTwice26/heroci/internal/store"
)

// Doctor checks a server from the outside, as `hero doctor` on the
// server does: whether hero serve runs or not, it reads the files.
func Doctor(ctx context.Context, configPath string) []doctor.Check {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return []doctor.Check{doctor.Failf("config", "fix server.yml, then check it with: hero serve --check", "%v", err)}
	}
	checks := []doctor.Check{doctor.Okf("config", "%s: %d repository(ies)", configPath, len(cfg.Repos))}
	if serverRunning(SocketPath(cfg.DataDir)) {
		checks = append(checks, doctor.Okf("hero serve", "running"))
	} else {
		checks = append(checks, doctor.Warnf("hero serve", "sudo systemctl start hero; journalctl -u hero shows why it stopped", "not running"))
	}
	dbPath := filepath.Join(cfg.DataDir, "hero.db")
	if schema, err := store.Check(ctx, dbPath); err != nil {
		checks = append(checks, doctor.Failf("database", "restore the newest backup: hero restore <file> (see docs/backup.md)", "%v", err))
	} else {
		checks = append(checks, doctor.Okf("database", "%s: intact, schema %d", dbPath, schema))
	}
	return append(checks, commonChecks(ctx, cfg)...)
}

// doctor checks the running server, for "doctor" over the CLI protocol.
func (a *api) doctor(ctx context.Context) []doctor.Check {
	checks := []doctor.Check{doctor.Okf("hero serve", "running hero %s", a.version)}
	if schema, err := a.db.QuickCheck(ctx); err != nil {
		checks = append(checks, doctor.Failf("database", "stop hero serve and restore the newest backup (see docs/backup.md)", "%v", err))
	} else {
		checks = append(checks, doctor.Okf("database", "intact, schema %d", schema))
	}
	checks = append(checks, commonChecks(ctx, a.cfg)...)
	return append(checks, a.notifyChecks(ctx)...)
}

// notifyChecks warns about channels whose last message did not arrive.
func (a *api) notifyChecks(ctx context.Context) []doctor.Check {
	channels, err := a.notifyChannels(ctx)
	if err != nil {
		return []doctor.Check{doctor.Failf("notify", "", "%v", err)}
	}
	var checks []doctor.Check
	for _, c := range channels {
		name := "notify " + c.Name
		if c.LastError != "" {
			checks = append(checks, doctor.Warnf(name, "check the channel in server.yml, then: hero notify test "+c.Name, "%d waiting; last error: %s", c.Pending, c.LastError))
		} else {
			checks = append(checks, doctor.Okf(name, "%s", c.Type))
		}
	}
	return checks
}

func commonChecks(ctx context.Context, cfg *Config) []doctor.Check {
	return []doctor.Check{
		keyCheck(cfg.SecretsKeyFile),
		doctor.Disk(cfg.DataDir),
		doctor.Git(ctx),
		backupCheck(filepath.Join(cfg.DataDir, "backups"), time.Now()),
		githubCheck(cfg),
	}
}

func keyCheck(path string) doctor.Check {
	const name = "secrets key"
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return doctor.Warnf(name, "sudo hero keygen "+path+" && sudo chown hero: "+path, "%s does not exist: secrets cannot be set or used", path)
	}
	if c := doctor.PrivateFile(name, path, ""); c.Status != doctor.OK {
		return c
	}
	if _, err := secrets.LoadKey(path); err != nil {
		return doctor.Failf(name, "restore the key from your safe copy", "%v", err)
	}
	return doctor.Okf(name, "%s", path)
}

// backupCheck looks at the newest backup, automatic or by hand.
func backupCheck(dir string, now time.Time) doctor.Check {
	const name = "backups"
	entries, err := os.ReadDir(dir)
	var newest time.Time
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	switch {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return doctor.Warnf(name, "", "cannot read %s: %v", dir, err)
	case newest.IsZero():
		return doctor.Warnf(name, "hero serve takes one a day; run hero backup now, and copy backups off this machine", "no backup in %s yet", dir)
	case now.Sub(newest) > 48*time.Hour:
		return doctor.Warnf(name, "check that hero serve runs; hero backup takes one now", "newest is from %s", newest.Format(time.DateTime))
	}
	return doctor.Okf(name, "newest from %s, in %s; copy them off this machine too", newest.Format(time.DateTime), dir)
}

func githubCheck(cfg *Config) doctor.Check {
	if cfg.GitHub == nil {
		return doctor.Okf("github", "not configured: runs are not shown on GitHub (see docs/github.md)")
	}
	if cfg.GitHub.AppID != 0 {
		return doctor.Okf("github", "GitHub App %d", cfg.GitHub.AppID)
	}
	return doctor.Okf("github", "token from %s", cfg.GitHub.TokenFile)
}
