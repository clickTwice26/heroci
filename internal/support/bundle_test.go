package support

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/secrets"
	"github.com/clickTwice26/heroci/internal/store"
)

const (
	sealedValue  = "sealed-secret-value-1234"
	webhookValue = "webhook-secret-value-5678"
)

// newServer is a server with one sealed secret and a webhook secret, whose
// log leaks both.
func newServer(t *testing.T) Source {
	t.Helper()
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	keyFile := filepath.Join(dir, "secrets.key")
	webhook := filepath.Join(dir, "webhook.secret")
	if err := secrets.GenerateKeyFile(keyFile); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(webhook, []byte(webhookValue+"\n"), 0o600)
	config := filepath.Join(dir, "server.yml")
	_ = os.WriteFile(config, fmt.Appendf(nil, "version: 1\ndata_dir: %s\nsecrets_key_file: %s\nrepos:\n  a/b: { clone_url: x, webhook_secret_file: %s }\n", data, keyFile, webhook), 0o600)

	_ = os.MkdirAll(data, 0o750)
	db, err := store.Open(context.Background(), filepath.Join(data, "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	key, _ := secrets.LoadKey(keyFile)
	sealed, _ := key.Seal("a/b", "TOKEN", []byte(sealedValue))
	if err := db.SetSecret(context.Background(), "a/b", "TOKEN", sealed, "t"); err != nil {
		t.Fatal(err)
	}
	_, _ = db.CreateRun(context.Background(), store.NewRun{Repo: "a/b", Event: "push", Ref: "main", SHA: "abc"}, "t")
	_ = db.Close()

	return Source{ConfigPath: config, HeroVersion: "test", Journal: func(context.Context) ([]byte, error) {
		return []byte("started\nleaked " + sealedValue + " and " + webhookValue + "\n"), nil
	}}
}

func read(t *testing.T, bundle []byte) map[string]string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(bundle))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	files := map[string]string{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(tr)
		files[h.Name] = string(data)
	}
}

func TestBundleHoldsNoSecret(t *testing.T) {
	var out bytes.Buffer
	names, err := Write(context.Background(), newServer(t), &out)
	if err != nil {
		t.Fatal(err)
	}
	files := read(t, out.Bytes())
	for _, want := range []string{"version.txt", "doctor.json", "server.yml", "data-dir.txt", "runs.json", "hero-serve.log"} {
		if _, ok := files[want]; !ok {
			t.Errorf("no %s in %v", want, names)
		}
	}
	for name, text := range files {
		if strings.Contains(text, sealedValue) || strings.Contains(text, webhookValue) {
			t.Errorf("%s holds a secret:\n%s", name, text)
		}
	}
	if !strings.Contains(files["hero-serve.log"], "leaked *** and ***") {
		t.Errorf("log: %s", files["hero-serve.log"])
	}
	if !strings.Contains(files["runs.json"], `"repo": "a/b"`) {
		t.Errorf("runs: %s", files["runs.json"])
	}
}

func TestBundleOfABrokenServer(t *testing.T) {
	src := Source{ConfigPath: filepath.Join(t.TempDir(), "missing.yml"), HeroVersion: "test",
		Journal: func(context.Context) ([]byte, error) { return nil, errors.New("no journal") }}
	var out bytes.Buffer
	if _, err := Write(context.Background(), src, &out); err != nil {
		t.Fatal(err)
	}
	files := read(t, out.Bytes())
	if !strings.Contains(files["server.yml.error.txt"], "missing.yml") || files["hero-serve.log.error.txt"] != "no journal\n" {
		t.Errorf("files = %v", files)
	}
}
