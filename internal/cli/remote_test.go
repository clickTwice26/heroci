//go:build unix

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/rpc"
	"github.com/clickTwice26/heroci/internal/server"
)

var quietLogger = slog.New(slog.NewTextHandler(io.Discard, nil))

// socketDir returns a fresh folder with a short path for unix sockets.
// t.TempDir puts the test name in the path, and macOS refuses socket paths
// over 104 bytes.
func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "hero")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// fakeServer serves h on a unix socket and returns "unix:<path>".
func fakeServer(t *testing.T, h rpc.Handler) string {
	t.Helper()
	path := filepath.Join(socketDir(t), "hero.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_ = rpc.Serve(context.Background(), conn, h, quietLogger)
				_ = conn.Close()
			}()
		}
	}()
	return "unix:" + path
}

// withHello answers "hello" and passes other requests to h.
func withHello(h rpc.Handler) rpc.Handler {
	return func(ctx context.Context, method string, params json.RawMessage, send func(any) error) (any, error) {
		if method == "hello" {
			return server.Hello{Version: "test", Protocol: rpc.Version}, nil
		}
		return h(ctx, method, params, send)
	}
}

// remoteCLI runs hero with the given environment variables.
func remoteCLI(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	app := &App{Version: "test", Dir: t.TempDir(), Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
		Getenv: func(k string) string { return env[k] }}
	code = app.Run(context.Background(), args)
	return code, out.String(), errOut.String()
}

func TestConnectNeedsAServer(t *testing.T) {
	r := &remoteFlags{}
	_, err := r.connect(context.Background(), &App{})
	if code, _ := errcode.Of(err); code != errcode.Usage {
		t.Errorf("err = %v", err)
	}
}

func TestConnectOverUnixSocket(t *testing.T) {
	target := fakeServer(t, withHello(nil))
	r := &remoteFlags{server: target}
	client, err := r.connect(context.Background(), &App{})
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
}

func TestConnectShowsWhySSHFailed(t *testing.T) {
	fakeSSH := filepath.Join(t.TempDir(), "ssh")
	script := "#!/bin/sh\necho 'hero@ci.example.com: Permission denied (publickey).' >&2\nexit 255\n"
	if err := os.WriteFile(fakeSSH, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	app := &App{Getenv: func(k string) string { return map[string]string{"HERO_SSH": fakeSSH}[k] }}
	_, err := (&remoteFlags{server: "hero@ci.example.com"}).connect(context.Background(), app)
	if code, _ := errcode.Of(err); code != errcode.ServerUnreachable || !strings.Contains(err.Error(), "Permission denied") {
		t.Errorf("err = %v", err)
	}

	_, err = (&remoteFlags{server: "-oProxyCommand=evil"}).connect(context.Background(), app)
	if err == nil || !strings.Contains(err.Error(), "must not start with '-'") {
		t.Errorf("an ssh option as server was not refused: %v", err)
	}
}
