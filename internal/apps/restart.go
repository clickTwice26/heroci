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

// maxAnswer bounds what a restart may print.
const maxAnswer = 64 << 10

// Restart asks systemd, through the socket Allow installed, to restart a
// service, and waits until it did. What systemctl printed goes to out.
func Restart(ctx context.Context, socket, service string, out io.Writer) error {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", socket)
	if errors.Is(err, fs.ErrNotExist) {
		return errcode.New(errcode.AppAccess, "heroci may not restart %s yet; on the server, run: sudo hero app allow %s --to <the deploy's to:>", service, service)
	}
	if err != nil {
		return errcode.Wrap(errcode.AppAccess, err, "cannot ask systemd to restart %s", service)
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	answer, err := io.ReadAll(io.LimitReader(conn, maxAnswer))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	text := strings.TrimSpace(string(answer))
	if message, ok := strings.CutSuffix(text, restarted); ok && err == nil {
		_, err = io.WriteString(out, message)
		return err
	}
	if text != "" {
		_, _ = io.WriteString(out, text+"\n")
	}
	return errcode.New(errcode.AppAccess, "%s did not restart; journalctl -u %s shows why", service, service)
}
