package upgrade

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/backup"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/store"
)

// Plan is one upgrade.
type Plan struct {
	Binary    string // the new hero, already verified
	Target    string // the installed hero, e.g. /usr/local/bin/hero
	DBPath    string // hero serve's database
	BackupDir string // where the database snapshot goes

	Stop    func(ctx context.Context) error
	Start   func(ctx context.Context) error
	Healthy func(ctx context.Context, version string) error // hero serve answers as version
	Logf    func(format string, args ...any)
}

// Previous is where the replaced binary is kept.
func (p Plan) Previous() string { return p.Target + ".previous" }

// Apply installs p.Binary and starts it, or puts everything back. It
// returns the version now running.
func Apply(ctx context.Context, p Plan) (string, error) {
	newVersion, err := Version(ctx, p.Binary)
	if err != nil {
		return "", errcode.Wrap(errcode.Upgrade, err, "the new binary does not run; nothing was changed")
	}
	oldVersion, err := Version(ctx, p.Target)
	if err != nil {
		return "", errcode.Wrap(errcode.Upgrade, err, "the installed hero does not run")
	}
	p.Logf("upgrading hero %s → %s", oldVersion, newVersion)

	snapshot, schema, err := p.snapshot(ctx)
	if err != nil {
		return "", errcode.Wrap(errcode.Upgrade, err, "snapshot the database; nothing was changed")
	}
	if err := copyFile(p.Target, p.Previous()); err != nil {
		return "", errcode.Wrap(errcode.Upgrade, err, "keep the installed binary; nothing was changed")
	}
	if err := copyFile(p.Binary, p.Target); err != nil {
		return "", errcode.Wrap(errcode.Upgrade, err, "install the new binary; the installed one is unchanged")
	}
	p.Logf("installed; restarting hero serve")

	err = p.Stop(ctx)
	if err == nil {
		err = p.Start(ctx)
	}
	if err == nil {
		err = p.Healthy(ctx, newVersion)
	}
	if err == nil {
		return newVersion, nil
	}

	p.Logf("hero serve %s did not come up (%v); rolling back", newVersion, err)
	if rbErr := p.rollback(context.WithoutCancel(ctx), snapshot, schema, oldVersion); rbErr != nil {
		return "", errcode.Wrap(errcode.Upgrade, rbErr, "rollback failed after the new hero did not start (%v): run sudo hero upgrade --rollback", err)
	}
	return oldVersion, errcode.Wrap(errcode.Upgrade, err, "hero %s did not start; hero %s runs again", newVersion, oldVersion)
}

// Rollback puts the previous binary back and starts it.
func Rollback(ctx context.Context, p Plan) (string, error) {
	version, err := Version(ctx, p.Previous())
	if err != nil {
		return "", errcode.Wrap(errcode.Upgrade, err, "no usable previous binary at %s", p.Previous())
	}
	return version, p.rollback(ctx, "", 0, version)
}

func (p Plan) rollback(ctx context.Context, snapshot string, schema int, version string) error {
	if err := p.Stop(ctx); err != nil {
		return err
	}
	// The new hero may have migrated the database, which the old one
	// cannot open. Then the snapshot goes back; the migrated database is
	// kept beside it.
	if snapshot != "" {
		now, _ := store.Check(ctx, p.DBPath) // returns the schema also when it is too new
		if now != schema {
			if err := restoreDB(snapshot, p.DBPath); err != nil {
				return err
			}
			p.Logf("database put back from %s (what ran since the upgrade is lost)", snapshot)
		}
	}
	if err := copyFile(p.Previous(), p.Target); err != nil {
		return err
	}
	if err := p.Start(ctx); err != nil {
		return err
	}
	return p.Healthy(ctx, version)
}

// snapshot copies the database before the new hero can migrate it.
func (p Plan) snapshot(ctx context.Context) (path string, schema int, err error) {
	if _, err := os.Stat(p.DBPath); errors.Is(err, fs.ErrNotExist) {
		return "", 0, nil // a server that never ran
	}
	if err := os.MkdirAll(p.BackupDir, 0o750); err != nil {
		return "", 0, err
	}
	path = filepath.Join(p.BackupDir, "hero-pre-upgrade-"+time.Now().UTC().Format("20060102T150405Z")+".db")
	schema, err = store.Snapshot(ctx, p.DBPath, path)
	if err == nil {
		p.Logf("database snapshot: %s", path)
	}
	return path, schema, err
}

// Version runs `<binary> version` and returns the version it prints.
func Version(ctx context.Context, binary string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "version").Output()
	if err != nil {
		return "", fmt.Errorf("%s version: %w", binary, err)
	}
	version, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "hero ")
	if !ok || version == "" || strings.ContainsAny(version, " \n") {
		return "", fmt.Errorf("%s is not a hero binary (it printed %q)", binary, out)
	}
	return version, nil
}

// copyFile replaces dest with src atomically: dest is either the old or
// the new file, never half of one, even if the machine stops.
func copyFile(src, dest string) error {
	in, err := os.Open(src) //nolint:gosec // paths from the upgrade plan
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp, err := os.CreateTemp(filepath.Dir(dest), "."+filepath.Base(dest)+".")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // fails harmlessly after the rename
	_, err = io.Copy(tmp, in)
	if err == nil {
		err = tmp.Chmod(0o755) // an executable for every user, like any installed command
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

// restoreDB puts snapshot in place of dbPath, moving the current database
// (and its WAL files) aside.
func restoreDB(snapshot, dbPath string) error {
	aside := dbPath + ".failed-upgrade-" + time.Now().UTC().Format("20060102T150405Z")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Rename(dbPath+suffix, aside+suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	data, err := os.ReadFile(snapshot) //nolint:gosec // our own snapshot
	if err != nil {
		return err
	}
	if err := os.WriteFile(dbPath, data, 0o600); err != nil { //nolint:gosec // the configured database path
		return err
	}
	backup.MatchOwner(dbPath, filepath.Dir(dbPath)) // upgrade runs as root; hero serve must write it
	return nil
}
