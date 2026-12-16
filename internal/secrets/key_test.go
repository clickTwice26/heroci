package secrets

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
)

func testKey(t *testing.T) (*Key, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secrets.key")
	if err := GenerateKeyFile(path); err != nil {
		t.Fatal(err)
	}
	k, err := LoadKey(path)
	if err != nil {
		t.Fatal(err)
	}
	return k, path
}

func TestSealOpen(t *testing.T) {
	k, _ := testKey(t)
	sealed, err := k.Seal("acme/app", "DB", []byte("postgres://u:p@h/db"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := k.Open("acme/app", "DB", sealed); err != nil || string(got) != "postgres://u:p@h/db" {
		t.Fatalf("open = %q, %v", got, err)
	}
	again, _ := k.Seal("acme/app", "DB", []byte("postgres://u:p@h/db"))
	if string(again) == string(sealed) {
		t.Error("same value sealed twice gives the same bytes: nonce not random")
	}
	for _, other := range [][2]string{{"acme/other", "DB"}, {"acme/app", "DB2"}} {
		if _, err := k.Open(other[0], other[1], sealed); !hasCode(err, errcode.SecretsKey) {
			t.Errorf("value moved to %v opened: %v", other, err)
		}
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := k.Open("acme/app", "DB", sealed); err == nil {
		t.Error("tampered value opened")
	}
	if _, err := k.Open("acme/app", "DB", []byte{1}); err == nil {
		t.Error("short value opened")
	}
}

func TestWrongKeyDoesNotOpen(t *testing.T) {
	k1, _ := testKey(t)
	k2, _ := testKey(t)
	sealed, _ := k1.Seal("r", "N", []byte("v"))
	if _, err := k2.Open("r", "N", sealed); err == nil {
		t.Error("opened with another key")
	}
}

func TestKeyFile(t *testing.T) {
	_, path := testKey(t)
	if err := GenerateKeyFile(path); !hasCode(err, errcode.SecretsKey) {
		t.Errorf("overwrote an existing key: %v", err)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadKey(path); !hasCode(err, errcode.SecretsKey) {
		t.Errorf("loaded a group-readable key: %v", err)
	}
	bad := filepath.Join(t.TempDir(), "bad.key")
	_ = os.WriteFile(bad, []byte("not a key\n"), 0o600)
	if _, err := LoadKey(bad); !hasCode(err, errcode.SecretsKey) {
		t.Errorf("loaded garbage: %v", err)
	}
	if _, err := LoadKey(filepath.Join(t.TempDir(), "missing")); !hasCode(err, errcode.SecretsKey) {
		t.Errorf("missing key: %v", err)
	}
}

func hasCode(err error, want errcode.Code) bool {
	code, ok := errcode.Of(err)
	return ok && code == want
}
