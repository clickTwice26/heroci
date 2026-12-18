//go:build unix

package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/artifacts"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
)

func TestArtifactsListAndDownload(t *testing.T) {
	// A real archive, made the way the server makes it.
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "app"), []byte("binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := t.TempDir()
	info, err := artifacts.Save(store, ws, "build", []string{"app"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	archived, err := os.ReadFile(filepath.Join(store, "build.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}

	target := fakeServer(t, withHello(func(_ context.Context, method string, params json.RawMessage, send func(any) error) (any, error) {
		switch method {
		case "artifacts.list":
			return []artifacts.Info{info}, nil
		case "artifacts.get":
			for chunk := range slicesOf(archived, 10) {
				_ = send(server.ArtifactChunk{Data: base64.StdEncoding.EncodeToString(chunk)})
			}
			return info, nil
		}
		return nil, errcode.New(errcode.UnsupportedRequest, "no")
	}))
	env := map[string]string{"HERO_SERVER": target}

	code, out, errOut := remoteCLI(t, env, "artifacts", "50")
	if code != ExitOK || !strings.Contains(out, "build") || !strings.Contains(out, "--job") {
		t.Errorf("list: exit %d, %q %q", code, out, errOut)
	}

	dir := filepath.Join(t.TempDir(), "got")
	if code, _, errOut := remoteCLI(t, env, "artifacts", "50", "--job", "build", "--out", dir); code != ExitOK {
		t.Fatalf("download: exit %d: %s", code, errOut)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "app")); string(got) != "binary" {
		t.Errorf("downloaded %q", got)
	}

	tarFile := filepath.Join(t.TempDir(), "a.tar.gz")
	if code, _, errOut := remoteCLI(t, env, "artifacts", "50", "--job", "build", "--tar", tarFile); code != ExitOK {
		t.Fatalf("--tar: exit %d: %s", code, errOut)
	}
	if got, _ := os.ReadFile(tarFile); !bytes.Equal(got, archived) {
		t.Error("--tar file differs from the archive")
	}
}

// slicesOf splits data into n-byte pieces.
func slicesOf(data []byte, n int) func(func([]byte) bool) {
	return func(yield func([]byte) bool) {
		for len(data) > 0 {
			k := min(n, len(data))
			if !yield(data[:k]) {
				return
			}
			data = data[k:]
		}
	}
}
