package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/doctor"
	"github.com/clickTwice26/heroci/internal/secrets"
	"github.com/clickTwice26/heroci/internal/store"
)

func checkNamed(checks []doctor.Check, name string) doctor.Check {
	for _, c := range checks {
		if c.Name == name {
			return c
		}
	}
	return doctor.Check{}
}

func TestDoctor(t *testing.T) {
	data := t.TempDir()
	key := filepath.Join(t.TempDir(), "secrets.key")
	path := writeConfig(t, "data_dir: "+data+"\nsecrets_key_file: "+key+"\n"+minimalServerConfig, 0o600)

	checks := Doctor(context.Background(), path)
	if c := checkNamed(checks, "database"); c.Status != doctor.Fail {
		t.Errorf("no database: %+v", c)
	}
	if c := checkNamed(checks, "secrets key"); c.Status != doctor.Warn || !strings.Contains(c.Fix, "keygen") {
		t.Errorf("no key: %+v", c)
	}
	if c := checkNamed(checks, "hero serve"); c.Status != doctor.Warn {
		t.Errorf("not running: %+v", c)
	}

	db, err := store.Open(context.Background(), filepath.Join(data, "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	_ = secrets.GenerateKeyFile(key)
	_ = os.MkdirAll(filepath.Join(data, "backups"), 0o750)
	_ = os.WriteFile(filepath.Join(data, "backups", "hero-auto-x.db"), []byte("x"), 0o600)
	checks = Doctor(context.Background(), path)
	for _, name := range []string{"config", "database", "secrets key", "backups"} {
		if c := checkNamed(checks, name); c.Status != doctor.OK {
			t.Errorf("%s: %+v", name, c)
		}
	}
}

func TestDoctorBadConfigStopsThere(t *testing.T) {
	checks := Doctor(context.Background(), filepath.Join(t.TempDir(), "missing.yml"))
	if len(checks) != 1 || checks[0].Status != doctor.Fail {
		t.Errorf("checks = %+v", checks)
	}
}

func TestBackupCheckAge(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "b.tar.gz")
	_ = os.WriteFile(file, nil, 0o600)
	old := time.Now().Add(-72 * time.Hour)
	_ = os.Chtimes(file, old, old)
	if c := backupCheck(dir, time.Now()); c.Status != doctor.Warn {
		t.Errorf("3-day-old backup: %+v", c)
	}
}

func TestDoctorOverTheProtocol(t *testing.T) {
	e := newAPIEnv(t)
	var checks []doctor.Check
	if err := e.call(t, "doctor", nil, &checks); err != nil {
		t.Fatal(err)
	}
	if c := checkNamed(checks, "database"); c.Status != doctor.OK {
		t.Errorf("database: %+v (all: %+v)", c, checks)
	}
}
