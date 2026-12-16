//go:build unix

package upgrade

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/store"
)

// server is an installed hero v1 with a database, and a new hero v2.
type server struct {
	plan    Plan
	started []string // the version installed at each start
	log     []string
}

func fakeHero(t *testing.T, path, version string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho hero "+version+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func newServer(t *testing.T, newVersion string) *server {
	t.Helper()
	dir := t.TempDir()
	s := &server{}
	s.plan = Plan{
		Binary: filepath.Join(dir, "hero-new"), Target: filepath.Join(dir, "hero"),
		DBPath: filepath.Join(dir, "data", "hero.db"), BackupDir: filepath.Join(dir, "data", "backups"),
		Stop: func(context.Context) error { return nil },
		Logf: func(format string, args ...any) { s.log = append(s.log, fmt.Sprintf(format, args...)) },
	}
	s.plan.Start = func(ctx context.Context) error {
		v, err := Version(ctx, s.plan.Target)
		s.started = append(s.started, v)
		return err
	}
	s.plan.Healthy = func(context.Context, string) error { return nil }
	fakeHero(t, s.plan.Target, "v1")
	fakeHero(t, s.plan.Binary, newVersion)
	_ = os.MkdirAll(filepath.Dir(s.plan.DBPath), 0o750)
	db, err := store.Open(context.Background(), s.plan.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	return s
}

func TestUpgrade(t *testing.T) {
	s := newServer(t, "v2")
	version, err := Apply(context.Background(), s.plan)
	if err != nil || version != "v2" {
		t.Fatalf("Apply = %q, %v", version, err)
	}
	if v, _ := Version(context.Background(), s.plan.Target); v != "v2" {
		t.Errorf("installed %s", v)
	}
	if v, _ := Version(context.Background(), s.plan.Previous()); v != "v1" {
		t.Errorf("previous is %s", v)
	}
	if snaps, _ := filepath.Glob(filepath.Join(s.plan.BackupDir, "hero-pre-upgrade-*.db")); len(snaps) != 1 {
		t.Errorf("snapshots: %v", snaps)
	}

	if version, err := Rollback(context.Background(), s.plan); err != nil || version != "v1" {
		t.Errorf("Rollback = %q, %v", version, err)
	}
	if v, _ := Version(context.Background(), s.plan.Target); v != "v1" {
		t.Errorf("after rollback %s is installed", v)
	}
}

func TestUpgradeRollsBackWhenTheNewHeroFails(t *testing.T) {
	s := newServer(t, "v2")
	s.plan.Healthy = func(_ context.Context, version string) error {
		if version == "v2" {
			// The new hero migrated the database, then died.
			conn, _ := sql.Open("sqlite", s.plan.DBPath)
			defer func() { _ = conn.Close() }()
			if _, err := conn.Exec("INSERT INTO schema_migrations (version, name, applied_at) VALUES (999, 'future', 0)"); err != nil {
				t.Fatal(err)
			}
			return errors.New("no answer")
		}
		return nil
	}
	version, err := Apply(context.Background(), s.plan)
	if code, _ := errcode.Of(err); code != errcode.Upgrade || version != "v1" {
		t.Fatalf("Apply = %q, %v", version, err)
	}
	if strings.Join(s.started, ",") != "v2,v1" {
		t.Errorf("started %v", s.started)
	}
	if schema, err := store.Check(context.Background(), s.plan.DBPath); err != nil || schema == 999 {
		t.Errorf("database not put back: schema %d, %v", schema, err)
	}
	if aside, _ := filepath.Glob(s.plan.DBPath + ".failed-upgrade-*"); len(aside) == 0 {
		t.Error("the migrated database was not kept")
	}
}

func TestUpgradeChangesNothingWhenTheNewBinaryDoesNotRun(t *testing.T) {
	s := newServer(t, "v2")
	_ = os.WriteFile(s.plan.Binary, []byte("#!/bin/sh\nexit 1\n"), 0o700)
	if _, err := Apply(context.Background(), s.plan); err == nil {
		t.Fatal("installed a binary that does not run")
	}
	if v, _ := Version(context.Background(), s.plan.Target); v != "v1" || len(s.started) != 0 {
		t.Errorf("installed %s, started %v", v, s.started)
	}
	if _, err := Version(context.Background(), "/bin/echo"); err == nil {
		t.Error("echo passed for hero")
	}
}
