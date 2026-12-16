package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/upgrade"
)

// releaseServer serves one signed release, as GitHub does.
func releaseServer(t *testing.T, binary []byte) (url, key string) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	name := upgrade.AssetName(runtime.GOOS, runtime.GOARCH)
	sum := sha256.Sum256(binary)
	sums := []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n")
	files := map[string][]byte{
		upgrade.SumsFile: sums,
		upgrade.SigFile:  []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sums))),
		name:             binary,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, prefix := range []string{"/latest/download/", "/download/v0.2.0/"} {
			if f, ok := strings.CutPrefix(r.URL.Path, prefix); ok && files[f] != nil {
				_, _ = w.Write(files[f])
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, base64.StdEncoding.EncodeToString(pub)
}

func TestFetchRelease(t *testing.T) {
	url, key := releaseServer(t, []byte("hero v0.2.0"))
	for _, version := range []string{"latest", "v0.2.0"} {
		path, err := fetchRelease(context.Background(), key, url, version, t.TempDir())
		if err != nil {
			t.Fatalf("%s: %v", version, err)
		}
		if data, _ := os.ReadFile(path); string(data) != "hero v0.2.0" {
			t.Errorf("%s: downloaded %q", version, data)
		}
	}
	_, otherKey := releaseServer(t, nil)
	if _, err := fetchRelease(context.Background(), otherKey, url, "latest", t.TempDir()); !hasUpgradeCode(err) {
		t.Errorf("accepted a release signed by another key: %v", err)
	}
	if _, err := fetchRelease(context.Background(), key, url, "v9.9.9", t.TempDir()); !hasUpgradeCode(err) {
		t.Errorf("missing release: %v", err)
	}
}

func hasUpgradeCode(err error) bool {
	code, _ := errcode.Of(err)
	return code == errcode.Upgrade
}

func TestUpgradeRollbackWithoutPrevious(t *testing.T) {
	config := filepath.Join(t.TempDir(), "server.yml")
	_ = os.WriteFile(config, []byte("version: 1\ndata_dir: "+t.TempDir()+"\n"), 0o600)
	code, _, errOut := runCLI(t, t.TempDir(), "upgrade", "--config", config, "--rollback", "--target", filepath.Join(t.TempDir(), "hero"))
	if code == ExitOK || !strings.Contains(errOut, "previous") {
		t.Errorf("exit %d: %s", code, errOut)
	}
}
