package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/secrets"
	"github.com/clickTwice26/heroci/internal/store"
)

// withVault gives the API env a vault, with a key unless noKey.
func withVault(t *testing.T, e *apiEnv, noKey bool) {
	t.Helper()
	keyFile := filepath.Join(t.TempDir(), "secrets.key")
	if !noKey {
		if err := secrets.GenerateKeyFile(keyFile); err != nil {
			t.Fatal(err)
		}
	}
	v, err := openVault(e.db, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	e.api.vault = v
	e.api.logger = slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestSecretsAPI(t *testing.T) {
	e := newAPIEnv(t)
	withVault(t, e, false)
	ctx := context.Background()

	if err := e.call(t, "secrets.set", SecretParams{Repo: "acme/app", Name: "DB_URL", Value: "postgres://x"}, nil); err != nil {
		t.Fatal(err)
	}
	var list []store.SecretInfo
	if err := e.call(t, "secrets.list", SecretParams{Repo: "acme/app"}, &list); err != nil || len(list) != 1 || list[0].UpdatedBy != "cli" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), "postgres") {
		t.Errorf("list shows a value: %s", raw)
	}
	values, err := e.api.vault.resolve(ctx, "acme/app", []string{"DB_URL", "UNSET"})
	if err != nil || values["DB_URL"] != "postgres://x" || len(values) != 1 {
		t.Errorf("resolve = %v, %v", values, err)
	}

	wantCode(t, e.call(t, "secrets.set", SecretParams{Repo: "acme/app", Name: "db-url", Value: "x"}, nil), errcode.Usage)
	wantCode(t, e.call(t, "secrets.set", SecretParams{Repo: "acme/app", Name: "HERO_X", Value: "x"}, nil), errcode.Usage)
	wantCode(t, e.call(t, "secrets.set", SecretParams{Repo: "acme/app", Name: "EMPTY"}, nil), errcode.Usage)
	wantCode(t, e.call(t, "secrets.set", SecretParams{Repo: "acme/nope", Name: "A", Value: "x"}, nil), errcode.ServerConfig)

	var deleted SecretDeleted
	if err := e.call(t, "secrets.delete", SecretParams{Repo: "acme/app", Name: "DB_URL"}, &deleted); err != nil || !deleted.Deleted {
		t.Errorf("delete = %+v, %v", deleted, err)
	}
}

func TestSecretsWithoutKey(t *testing.T) {
	e := newAPIEnv(t)
	withVault(t, e, true)
	wantCode(t, e.call(t, "secrets.set", SecretParams{Repo: "acme/app", Name: "A", Value: "x"}, nil), errcode.SecretsKey)
	// Nothing listed, nothing to open: a server without secrets works.
	if values, err := e.api.vault.resolve(context.Background(), "acme/app", []string{"A"}); err != nil || len(values) != 0 {
		t.Errorf("resolve = %v, %v", values, err)
	}
}

func TestUnsafeKeyStopsStartup(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "secrets.key")
	if err := secrets.GenerateKeyFile(keyFile); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(keyFile, 0o644)
	if _, err := openVault(nil, keyFile); err == nil {
		t.Error("a world-readable key was accepted")
	}
}

func TestDefaultKeyFile(t *testing.T) {
	if got := defaultKeyFile(""); got != "/etc/hero/secrets.key" {
		t.Errorf("no credentials: %s", got)
	}
	dir := t.TempDir()
	if got := defaultKeyFile(dir); got != "/etc/hero/secrets.key" {
		t.Errorf("credential missing: %s", got)
	}
	_ = os.WriteFile(filepath.Join(dir, "secrets.key"), []byte("k"), 0o600)
	if got := defaultKeyFile(dir); got != filepath.Join(dir, "secrets.key") {
		t.Errorf("credential present: %s", got)
	}
}
