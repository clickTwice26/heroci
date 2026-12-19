package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/agentapi"
	"github.com/clickTwice26/heroci/internal/archive"
	"github.com/clickTwice26/heroci/internal/pki"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/store"
)

type agentEnv struct {
	db   *store.DB
	srv  *agentServer
	addr string
}

func newAgentEnv(t *testing.T) *agentEnv {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ca, err := pki.LoadOrCreateCA(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &agentServer{db: db, ca: ca, dispatch: newDispatcher(db), logger: quiet}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = s.serve(ctx, ln, []string{"127.0.0.1"}) }()
	return &agentEnv{db: db, srv: s, addr: "https://" + ln.Addr().String()}
}

// client trusts the CA, with an optional client certificate.
func (e *agentEnv) client(cert *tls.Certificate) *http.Client {
	cfg := &tls.Config{RootCAs: e.srv.ca.Pool(), MinVersion: tls.VersionTLS13}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{*cert}
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 30 * time.Second}
}

// join adds an agent and joins it, returning its client certificate.
func (e *agentEnv) join(t *testing.T, name string, labels ...string) (*tls.Certificate, int) {
	t.Helper()
	token := name + ".secret"
	_ = e.db.AddAgent(context.Background(), name, labels, token, time.Now().Add(time.Hour).UnixMilli(), "test")
	key, _ := pki.NewKey()
	csr, _ := pki.CertRequest(key, name)
	body, _ := json.Marshal(agentapi.JoinRequest{Token: token, CSR: string(csr)})
	resp, err := e.client(nil).Post(e.addr+agentapi.JoinPath, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	var c agentapi.Certificate
	_ = json.NewDecoder(resp.Body).Decode(&c)
	keyPEM, _ := pki.EncodeKey(key)
	cert, err := tls.X509KeyPair([]byte(c.Cert), keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return &cert, resp.StatusCode
}

func TestAgentJoinAndRevoke(t *testing.T) {
	e := newAgentEnv(t)
	cert, code := e.join(t, "box", "gpu")
	if cert == nil {
		t.Fatalf("join: status %d", code)
	}
	if _, code := e.join(t, "box", "gpu"); code != http.StatusForbidden {
		t.Errorf("join with a spent token: status %d", code)
	}

	claim := func(c *http.Client) int {
		resp, err := c.Get(e.addr + agentapi.ClaimPath)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if code := claim(e.client(nil)); code != http.StatusUnauthorized {
		t.Errorf("claim without certificate: %d", code)
	}
	if err := e.db.RevokeAgent(context.Background(), "box"); err != nil {
		t.Fatal(err)
	}
	if code := claim(e.client(cert)); code != http.StatusForbidden {
		t.Errorf("claim after revoke: %d", code)
	}
}

// TestAgentRunsATask drives the endpoints the way hero agent does.
func TestAgentRunsATask(t *testing.T) {
	e := newAgentEnv(t)
	cert, _ := e.join(t, "box", "gpu")
	c := e.client(cert)

	workspace := t.TempDir()
	_ = os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package main"), 0o600)
	var log bytes.Buffer
	opts := remoteOpts(&log)
	opts.Dir = workspace
	done := make(chan runner.Status, 1)
	go func() {
		status, _, _ := e.srv.dispatch.Run(context.Background(), store.Run{ID: 7, Repo: "acme/app"}, gpuJob(), opts)
		done <- status
	}()

	resp, err := c.Get(e.addr + agentapi.ClaimPath)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("claim: %v %v", resp, err)
	}
	var task agentapi.Task
	_ = json.NewDecoder(resp.Body).Decode(&task)
	_ = resp.Body.Close()

	src, err := c.Get(e.addr + agentapi.SourcePath + task.ID)
	if err != nil {
		t.Fatal(err)
	}
	checkout := t.TempDir()
	if err := archive.Unpack(src.Body, checkout); err != nil {
		t.Fatal(err)
	}
	_ = src.Body.Close()
	if _, err := os.Stat(filepath.Join(checkout, "main.go")); err != nil {
		t.Errorf("source not sent: %v", err)
	}

	post := func(path, body string) int {
		resp, err := c.Post(e.addr+path+task.ID, "text/plain", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if code := post(agentapi.LogPath, "train | ▶ step\n"); code != http.StatusNoContent {
		t.Errorf("log: %d", code)
	}
	var art bytes.Buffer
	_ = os.WriteFile(filepath.Join(checkout, "model.bin"), []byte("weights"), 0o600)
	_, _ = archive.Pack(&art, checkout, []string{"model.bin"})
	if code := post(agentapi.ArtifactsPath, art.String()); code != http.StatusNoContent {
		t.Errorf("artifacts: %d", code)
	}
	if code := post(agentapi.ResultPath, `{"status":"success"}`); code != http.StatusNoContent {
		t.Errorf("result: %d", code)
	}

	if status := <-done; status != runner.Success {
		t.Errorf("status = %v", status)
	}
	if !strings.Contains(log.String(), "train | ▶ step") {
		t.Errorf("log not relayed:\n%s", log.String())
	}
	if got, _ := os.ReadFile(filepath.Join(workspace, "model.bin")); string(got) != "weights" {
		t.Errorf("artifact not unpacked: %q", got)
	}
	if code := post(agentapi.LogPath, "late\n"); code != http.StatusGone {
		t.Errorf("log after the end: %d, want 410", code)
	}
}
