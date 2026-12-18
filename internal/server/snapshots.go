package server

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/artifacts"
	"github.com/clickTwice26/heroci/internal/store"
)

// Automatic snapshots: one database copy a day, the last keepSnapshots
// kept. They cover the gap until someone runs hero backup; they hold no
// config and no keys.
const (
	snapshotEvery  = 24 * time.Hour
	keepSnapshots  = 7
	snapshotPrefix = "hero-auto-"
)

type snapshotter struct {
	db        *store.DB
	dir       string // <data_dir>/backups
	artifacts string // <data_dir>/artifacts: expired ones are deleted hourly; "": none
	logger    *slog.Logger
	now       func() time.Time
}

// loop takes a snapshot when the newest is a day old, checking hourly,
// so a server restarted every few hours still gets its daily copy.
func (s *snapshotter) loop(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := s.once(ctx); err != nil && ctx.Err() == nil {
			s.logger.Warn("automatic database snapshot failed", "err", err)
		}
		s.pruneArtifacts()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// once takes a snapshot if one is due and prunes old ones.
func (s *snapshotter) once(ctx context.Context) error {
	existing, err := s.list()
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		if info, err := os.Stat(filepath.Join(s.dir, existing[len(existing)-1])); err == nil && s.now().Sub(info.ModTime()) < snapshotEvery {
			return nil
		}
	}
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return err
	}
	name := snapshotPrefix + s.now().UTC().Format("20060102T150405Z") + ".db"
	tmp := filepath.Join(s.dir, "."+name)
	if err := s.db.Backup(ctx, tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(s.dir, name)); err != nil {
		return err
	}
	s.logger.Info("database snapshot taken", "file", name)
	return s.prune()
}

// list returns the automatic snapshots, oldest first (names sort by time).
func (s *snapshotter) list() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), snapshotPrefix) && strings.HasSuffix(e.Name(), ".db") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

func (s *snapshotter) prune() error {
	names, err := s.list()
	if err != nil || len(names) <= keepSnapshots {
		return err
	}
	for _, name := range names[:len(names)-keepSnapshots] {
		if err := os.Remove(filepath.Join(s.dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// pruneArtifacts deletes artifacts past their retention.
func (s *snapshotter) pruneArtifacts() {
	if s.artifacts == "" {
		return
	}
	n, err := artifacts.Prune(s.artifacts, s.now())
	if err != nil {
		s.logger.Warn("delete expired artifacts", "err", err)
	} else if n > 0 {
		s.logger.Info("deleted expired artifacts", "count", n)
	}
}
