//go:build unix

package cli

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

func TestRPCPipesToTheSocket(t *testing.T) {
	path := filepath.Join(socketDir(t), "hero.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() { // a fake daemon that echoes one line in upper case
		conn, err := l.Accept()
		if err != nil {
			return
		}
		line, _ := bufio.NewReader(conn).ReadString('\n')
		_, _ = conn.Write([]byte(strings.ToUpper(line)))
		_ = conn.Close()
	}()

	var out, errOut bytes.Buffer
	app := &App{Version: "test", Stdin: strings.NewReader("hello\n"), Stdout: &out, Stderr: &errOut}
	if code := app.Run(context.Background(), []string{"rpc", "--socket", path}); code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if out.String() != "HELLO\n" {
		t.Errorf("stdout = %q", out.String())
	}
}

func TestRPCWithoutServer(t *testing.T) {
	code, _, errOut := runCLI(t, t.TempDir(), "rpc", "--socket", filepath.Join(t.TempDir(), "none.sock"))
	if code != ExitFailure || !strings.Contains(errOut, "HERO-E4001") {
		t.Errorf("exit %d, stderr %s", code, errOut)
	}
}
