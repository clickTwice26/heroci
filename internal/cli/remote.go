package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/rpc"
	"github.com/clickTwice26/heroci/internal/server"
)

// remoteFlags are the flags every command that talks to the server has.
type remoteFlags struct {
	server string
	json   bool
}

func addRemoteFlags(fs *flag.FlagSet) *remoteFlags {
	r := &remoteFlags{}
	fs.StringVar(&r.server, "server", "", "server to talk to: [user@]host for SSH, or unix:/path/to/hero.sock (default $HERO_SERVER)")
	fs.BoolVar(&r.json, "json", false, "print JSON instead of text")
	return r
}

// connect opens a connection to the server and checks it speaks our
// protocol. The caller must Close the client.
func (r *remoteFlags) connect(ctx context.Context, app *App) (*rpc.Client, error) {
	target := firstNonEmpty(r.server, app.env("HERO_SERVER"))
	if target == "" {
		return nil, errcode.New(errcode.Usage, "no server given: pass --server user@host or set HERO_SERVER")
	}

	var conn io.ReadWriteCloser
	var err error
	if path, ok := strings.CutPrefix(target, "unix:"); ok {
		var d net.Dialer
		conn, err = d.DialContext(ctx, "unix", path)
	} else {
		conn, err = dialSSH(firstNonEmpty(app.env("HERO_SSH"), "ssh"), target)
	}
	if err != nil {
		return nil, errcode.Wrap(errcode.ServerUnreachable, err, "connect to %s", target)
	}

	client := rpc.NewClient(conn)
	var hello server.Hello
	if err := client.Call(ctx, "hello", nil, &hello); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

// dialSSH runs `ssh <target> hero rpc` and talks to it over stdin/stdout,
// the way git talks to a remote. It uses the user's own ssh: their keys,
// agent, ~/.ssh/config and known_hosts.
func dialSSH(sshCommand, target string) (*sshConn, error) {
	if strings.HasPrefix(target, "-") {
		return nil, fmt.Errorf("server %q must not start with '-'", target) // it would be an ssh option
	}
	// BatchMode: never stop to ask for a password; stdin carries the protocol.
	cmd := exec.Command(sshCommand, "-T", "-o", "BatchMode=yes", target, "hero", "rpc")
	c := &sshConn{cmd: cmd}
	cmd.Stderr = &c.stderr
	var err error
	if c.in, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if c.out, err = cmd.StdoutPipe(); err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return c, nil
}

// sshConn is a connection through an ssh process.
type sshConn struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    io.ReadCloser
	stderr lockedBuffer
	once   sync.Once
}

// Write and Read add what ssh printed to stderr to a failure, because it
// says why (for example "Permission denied (publickey)"). If ssh exits at
// once, either can be the first to fail.
func (c *sshConn) Write(p []byte) (int, error) {
	n, err := c.in.Write(p)
	if err != nil {
		return n, c.explain(err)
	}
	return n, nil
}

func (c *sshConn) Read(p []byte) (int, error) {
	n, err := c.out.Read(p)
	if err != nil && errors.Is(err, io.EOF) {
		return n, c.explain(err)
	}
	return n, err
}

// explain waits for ssh to exit, which also means its stderr has been
// read to the end, and returns its last line as the error.
func (c *sshConn) explain(err error) error {
	_ = c.Close()
	if msg := c.stderr.lastLine(); msg != "" {
		return fmt.Errorf("ssh: %s", msg)
	}
	return err
}

// Close ends the session: closing stdin makes ssh exit; if it does not,
// it is killed.
func (c *sshConn) Close() error {
	c.once.Do(func() {
		_ = c.in.Close()
		done := make(chan struct{})
		go func() { _ = c.cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = c.cmd.Process.Kill()
			<-done
		}
	})
	return nil
}

// lockedBuffer collects ssh's stderr, written by another goroutine.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) lastLine() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(b.buf.String()), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
