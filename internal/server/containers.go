package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"time"

	"github.com/clickTwice26/heroci/internal/container"
)

// containerOwner labels the containers this server's jobs start. It
// includes a hash of the data dir, so two servers on one machine (or a
// test) never remove each other's containers.
func containerOwner(dataDir string) string {
	sum := sha256.Sum256([]byte(dataDir))
	return "hero-server-" + hex.EncodeToString(sum[:6])
}

// containerEngine finds docker or podman, and removes the containers and
// networks that jobs left behind when heroci last stopped without
// cleaning up (a crash, a power cut). Without an engine it returns nil,
// and only jobs that need one fail.
func (s *Server) containerEngine(ctx context.Context) *container.Engine {
	engine, err := container.Detect(os.Getenv, containerOwner(s.cfg.DataDir))
	if err != nil {
		s.logger.Info("no container engine: jobs with container: or services: will fail", "reason", err)
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := engine.RemoveOwned(ctx); err != nil {
		s.logger.Warn("cannot remove containers left by an earlier run", "engine", engine.Bin, "err", err)
	}
	return engine
}
