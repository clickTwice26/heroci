package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/archive"
	"github.com/clickTwice26/heroci/internal/artifacts"
	"github.com/clickTwice26/heroci/internal/errcode"
)

func TestAPIArtifacts(t *testing.T) {
	e := newAPIEnv(t)
	e.api.artifactDir = t.TempDir()
	id := e.queue(t, "acme/app")

	var empty []artifacts.Info
	if err := e.call(t, "artifacts.list", ArtifactsParams{ID: id}, &empty); err != nil || len(empty) != 0 {
		t.Fatalf("list before any: %v, %v", empty, err)
	}

	ws := t.TempDir()
	big := bytes.Repeat([]byte("0123456789"), 100_000) // several chunks, even compressed
	if err := os.WriteFile(filepath.Join(ws, "app"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := artifacts.Save(artifacts.RunDir(e.api.artifactDir, id), ws, "build", []string{"app"}, time.Hour); err != nil {
		t.Fatal(err)
	}

	var list []artifacts.Info
	if err := e.call(t, "artifacts.list", ArtifactsParams{ID: id}, &list); err != nil || len(list) != 1 {
		t.Fatalf("list = %v, %v", list, err)
	}

	var archived bytes.Buffer
	raw, _ := json.Marshal(ArtifactsParams{ID: id, Job: "build"})
	if _, err := e.api.handle(context.Background(), "artifacts.get", raw, func(ev any) error {
		data, err := base64.StdEncoding.DecodeString(ev.(ArtifactChunk).Data)
		archived.Write(data)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := archive.Unpack(&archived, out); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "app")); !bytes.Equal(got, big) {
		t.Errorf("downloaded %d bytes, want %d", len(got), len(big))
	}

	wantCode(t, e.call(t, "artifacts.get", ArtifactsParams{ID: id, Job: "nope"}, nil), errcode.Usage)
	wantCode(t, e.call(t, "artifacts.list", ArtifactsParams{ID: 999}, nil), errcode.RunNotFound)
}
