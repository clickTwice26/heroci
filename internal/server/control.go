package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/clickTwice26/heroci/internal/rpc"
)

// SocketPath is where hero serve listens for the CLI. `hero rpc`, run by
// the CLI over SSH, connects here.
func SocketPath(dataDir string) string {
	return filepath.Join(dataDir, "hero.sock")
}

// listenControl opens the control socket. Only the hero user and its
// group may connect: whoever can connect can cancel and rerun runs.
func listenControl(path string) (net.Listener, error) {
	// A socket file left by a crash is in the way and is removed, but not
	// one that another running daemon still answers on.
	if conn, err := net.DialTimeout("unix", path, time.Second); err == nil {
		_ = conn.Close()
		return nil, fmt.Errorf("another hero serve is already running (it answers on %s)", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("remove stale socket: %w", err)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o660); err != nil { //nolint:gosec // the hero group is how admins get CLI access
		_ = l.Close()
		return nil, fmt.Errorf("restrict %s: %w", path, err)
	}
	return l, nil
}

// serveControl answers CLI connections until the listener is closed, then
// waits for open connections, which end when ctx is done.
func (s *Server) serveControl(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		conn, err := s.control.Accept()
		if err != nil {
			return // closed for shutdown
		}
		wg.Go(func() {
			defer func() { _ = conn.Close() }()
			stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
			defer stop()
			if err := rpc.Serve(ctx, conn, s.api.handle, s.logger); err != nil {
				s.logger.Debug("control connection ended", "err", err)
			}
		})
	}
}
