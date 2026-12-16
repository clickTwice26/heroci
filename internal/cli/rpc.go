package cli

import (
	"context"
	"errors"
	"io"
	"net"
	"path/filepath"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
)

// defaultSocket is the control socket of a server using the default data_dir.
var defaultSocket = server.SocketPath(filepath.FromSlash("/var/lib/hero"))

// runRPC connects stdin and stdout to the server's control socket. The
// CLI on a developer's computer runs it as `ssh <server> hero rpc`; the
// conversation itself is package rpc's protocol, which this only carries.
func runRPC(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("rpc")
	socket := fs.String("socket", "", "control socket of hero serve (default $HERO_SOCKET or "+defaultSocket+")")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	path := firstNonEmpty(*socket, app.env("HERO_SOCKET"), defaultSocket)

	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return errcode.Wrap(errcode.ServerUnreachable, err, "connect to hero serve at %s", path)
	}
	defer func() { _ = conn.Close() }()
	return pipe(conn.(*net.UnixConn), app.Stdin, app.Stdout)
}

// pipe copies in → conn and conn → out until the server closes the
// connection. When in ends, the server is told so, and may still answer.
func pipe(conn *net.UnixConn, in io.Reader, out io.Writer) error {
	go func() {
		_, _ = io.Copy(conn, in)
		_ = conn.CloseWrite()
	}()
	if _, err := io.Copy(out, conn); err != nil && !errors.Is(err, net.ErrClosed) {
		return errcode.Wrap(errcode.ServerUnreachable, err, "connection to hero serve")
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
