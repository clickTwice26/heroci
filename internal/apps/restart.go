package apps

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// maxAnswer bounds what a helper may print.
const maxAnswer = 64 << 10

// ErrNotAllowed means an administrator has not installed the socket.
var ErrNotAllowed = errors.New("not allowed on this server yet")

// Restart asks systemd, through the socket Allow installed, to restart a
// service, and waits until it did. What systemctl printed goes to out.
func Restart(ctx context.Context, socket, service string, out io.Writer) error {
	err := Ask(ctx, socket, nil, restarted, out)
	if errors.Is(err, ErrNotAllowed) {
		return errcode.New(errcode.AppAccess, "heroci may not restart %s yet; on the server, run: sudo hero app allow %s --to <the deploy's to:>", service, service)
	}
	if err != nil {
		return errcode.Wrap(errcode.AppAccess, err, "%s did not restart; journalctl -u %s shows why", service, service)
	}
	return nil
}

// Ask sends request to a helper systemd starts as root, and waits for its
// answer. It worked if the last line is done; the rest goes to out.
func Ask(ctx context.Context, socket string, request []byte, done string, out io.Writer) error {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", socket)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotAllowed
	}
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	if len(request) > 0 {
		if _, err := conn.Write(request); err != nil {
			return err
		}
		if err := conn.(*net.UnixConn).CloseWrite(); err != nil { // the end of the request
			return err
		}
	}
	answer, err := io.ReadAll(io.LimitReader(conn, maxAnswer))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	message, ok := strings.CutSuffix(strings.TrimSpace(string(answer)), done)
	if message != "" {
		_, _ = io.WriteString(out, strings.TrimSpace(message)+"\n")
	}
	if !ok {
		return errors.New("systemd's helper failed")
	}
	return nil
}
