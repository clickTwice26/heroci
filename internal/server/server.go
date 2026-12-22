package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/deploy"
	"github.com/clickTwice26/heroci/internal/inbox"
	"github.com/clickTwice26/heroci/internal/notify"
	"github.com/clickTwice26/heroci/internal/oidc"
	"github.com/clickTwice26/heroci/internal/report"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/systemd"
	"github.com/clickTwice26/heroci/internal/worker"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// Server is a running hero serve.
type Server struct {
	cfg       *Config
	version   string
	logger    *slog.Logger
	db        *store.DB
	intake    *intake
	pool      *worker.Pool
	api       *api
	reporter  *report.Reporter
	sender    *notify.Sender
	reconcile *reconciler
	schedule  *scheduler
	follow    *follower
	snapshots *snapshotter
	listener  net.Listener // webhooks (TCP)
	control   net.Listener // CLI requests (unix socket)

	agents        *agentServer // nil without agents: in server.yml
	agentListener net.Listener
	issuer        *oidc.Issuer // nil without oidc: in server.yml
}

// New prepares the server: data directories, database, crash recovery and
// the listening socket. Nothing runs yet; call Serve.
// version is reported to the CLI.
func New(ctx context.Context, cfg *Config, version string, logger *slog.Logger) (*Server, error) {
	dirs := map[string]string{}
	for _, name := range []string{"inbox", "repos", "work", "logs", "skip", "cache", "artifacts", "actions"} {
		dirs[name] = filepath.Join(cfg.DataDir, name)
		if err := os.MkdirAll(dirs[name], 0o750); err != nil {
			return nil, fmt.Errorf("create %s: %w", dirs[name], err)
		}
	}

	db, err := store.Open(ctx, filepath.Join(cfg.DataDir, "hero.db"))
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, version: version, logger: logger, db: db}
	if err := s.prepare(ctx, dirs); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Server) prepare(ctx context.Context, dirs map[string]string) error {
	in, err := inbox.Open(dirs["inbox"])
	if err != nil {
		return err
	}
	vault, err := openVault(s.db, s.cfg.SecretsKeyFile)
	if err != nil {
		return err
	}
	deps := worker.Deps{
		Secrets:     vault.resolve,
		DB:          s.db,
		Mirrors:     workspace.NewMirrors(dirs["repos"]),
		CloneURL:    s.cfg.CloneURL,
		Shadow:      s.cfg.Shadow,
		WorkDir:     dirs["work"],
		LogDir:      dirs["logs"],
		SkipDir:     dirs["skip"],
		CacheDir:    dirs["cache"],
		ActionsDir:  dirs["actions"],
		ArtifactDir: dirs["artifacts"],
	}
	if s.cfg.OIDC != nil {
		key, err := oidc.LoadOrCreateKey(filepath.Join(s.cfg.DataDir, "oidc", "signing-key.pem"))
		if err != nil {
			return err
		}
		if s.issuer, err = oidc.NewIssuer(s.cfg.OIDC.Issuer, key); err != nil {
			return err
		}
		deps.IDTokens = s.issuer
	}
	deps.Engine = s.containerEngine(ctx)
	if err := s.prepareAgents(&deps); err != nil {
		return err
	}
	// Deploys first: an environment left half-switched by a crash goes back
	// to its last good release before anything else runs.
	deps.Deployer = &deploy.Engine{DB: s.db, Env: worker.SafeEnv(), StateDir: filepath.Join(s.cfg.DataDir, "deploys")}
	if err := deps.Deployer.Recover(ctx, logWriter{s.logger}, s.logger); err != nil {
		return fmt.Errorf("recover deploys after restart: %w", err)
	}
	if _, err := worker.Recover(ctx, deps, s.cfg.MaxAttempts, s.logger); err != nil {
		return fmt.Errorf("recover after restart: %w", err)
	}
	s.pool = worker.NewPool(deps, s.cfg.Workers, s.logger)
	s.intake = newIntake(s.cfg, in, s.db, s.pool.Wake, s.logger)
	s.snapshots = &snapshotter{db: s.db, dir: filepath.Join(s.cfg.DataDir, "backups"), artifacts: dirs["artifacts"], logger: s.logger, now: time.Now}
	s.reconcile = &reconciler{cfg: s.cfg, db: s.db, heads: workspace.RemoteHeads, wake: s.pool.Wake, logger: s.logger}
	s.schedule = &scheduler{cfg: s.cfg, db: s.db, mirrors: deps.Mirrors, wake: s.pool.Wake, logger: s.logger, now: time.Now}
	s.follow = &follower{cfg: s.cfg, db: s.db, mirrors: deps.Mirrors, wake: s.pool.Wake, logger: s.logger}
	s.reporter = &report.Reporter{
		DB: s.db, API: s.cfg.API(), Enabled: s.cfg.Reports,
		LogDir: dirs["logs"], WorkDir: dirs["work"], Logger: s.logger,
	}
	s.sender = &notify.Sender{DB: s.db, Targets: s.cfg.notifyTargets(), Muted: s.cfg.Shadow, Logger: s.logger}
	s.api = &api{
		vault:       vault,
		logger:      s.logger,
		cfg:         s.cfg,
		version:     s.version,
		db:          s.db,
		pool:        s.pool,
		mirrors:     deps.Mirrors,
		wake:        s.pool.Wake,
		logDir:      dirs["logs"],
		artifactDir: dirs["artifacts"],
		poll:        250 * time.Millisecond,
		agents:      s.agents,
	}

	// Bind now, so a busy port fails at startup, not after "ready".
	if s.control, err = listenControl(SocketPath(s.cfg.DataDir)); err != nil {
		return err
	}
	if s.listener, err = net.Listen("tcp", s.cfg.Listen); err != nil {
		_ = s.control.Close()
		return fmt.Errorf("listen on %s: %w", s.cfg.Listen, err)
	}
	return nil
}

// Addr is the address the webhook server listens on.
func (s *Server) Addr() string { return s.listener.Addr().String() }

// Serve runs until ctx is cancelled, then shuts down gracefully (see doc.go).
func (s *Server) Serve(ctx context.Context) error {
	defer func() {
		if err := s.db.Close(); err != nil {
			s.logger.Error("close database", "err", err)
		}
	}()

	background := context.WithoutCancel(ctx)
	stopIntake, stopIntakeNow := context.WithCancel(background)
	stopClaiming, stopClaimingNow := context.WithCancel(background)
	killRuns, killRunsNow := context.WithCancel(background)
	defer stopIntakeNow()
	defer stopClaimingNow()
	defer killRunsNow()

	intakeDone := goDone(func() { s.intake.processLoop(stopIntake) })
	reconcileDone := goDone(func() { s.reconcile.loop(stopIntake) })
	scheduleDone := goDone(func() { s.schedule.loop(stopIntake) })
	followDone := goDone(func() { s.follow.loop(stopIntake) })
	snapshotsDone := goDone(func() { s.snapshots.loop(stopIntake) })
	poolDone := goDone(func() { s.pool.Run(stopClaiming, killRuns) })
	// Agents outlive the runs: jobs running on them finish within the grace period.
	stopAgents, stopAgentsNow := context.WithCancel(background)
	defer stopAgentsNow()
	agentsDone := goDone(func() { s.serveAgents(stopAgents) })
	stopControl, stopControlNow := context.WithCancel(background)
	defer stopControlNow()
	controlDone := goDone(func() { s.serveControl(stopControl) })
	// Reports and notifications outlive the runs, to send their final states. What is not
	// sent by shutdown stays in the outbox for the next start.
	stopReports, stopReportsNow := context.WithCancel(background)
	defer stopReportsNow()
	reportsDone := goDone(func() { s.reporter.Loop(stopReports) })
	senderDone := goDone(func() { s.sender.Loop(stopReports) })

	httpServer := s.httpServer()
	httpErr := make(chan error, 1)
	go func() { httpErr <- httpServer.Serve(s.listener) }()

	s.logger.Info("hero serve ready", "listen", s.Addr(), "repos", len(s.cfg.Repos), "workers", s.cfg.Workers)
	s.notify(systemd.Ready)
	go s.watchdog(stopIntake)

	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-httpErr:
		s.logger.Error("webhook server stopped", "err", serveErr)
	}

	s.logger.Info("shutting down")
	s.notify(systemd.Stopping)
	shutdownCtx, cancel := context.WithTimeout(background, 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx) // stop taking webhooks
	_ = s.control.Close()                // and CLI requests
	stopControlNow()
	<-controlDone
	stopIntakeNow()
	<-intakeDone
	<-reconcileDone
	<-scheduleDone
	<-followDone
	<-snapshotsDone
	stopClaimingNow() // running runs may finish...
	select {
	case <-poolDone:
	case <-time.After(time.Duration(s.cfg.ShutdownGrace)):
		s.logger.Warn("shutdown grace period over; interrupting running runs")
		killRunsNow() // ...until the grace period is over
		<-poolDone
	}
	stopAgentsNow()
	<-agentsDone
	// Stop the loops first: two deliveries at once would send things twice.
	stopReportsNow()
	<-reportsDone
	<-senderDone
	flushCtx, cancelFlush := context.WithTimeout(background, 10*time.Second)
	defer cancelFlush()
	senderFlushed := goDone(func() { s.sender.DeliverDue(flushCtx) })
	s.reporter.DeliverDue(flushCtx) // the final states, if GitHub answers quickly
	<-senderFlushed
	s.logger.Info("stopped")
	if errors.Is(serveErr, http.ErrServerClosed) {
		return nil
	}
	return serveErr
}

func (s *Server) httpServer() *http.Server {
	mux := http.NewServeMux()
	mux.Handle("/webhook/github", s.intake)
	mux.HandleFunc("GET /badge/{owner}/{name}", s.serveBadge)
	if s.issuer != nil {
		issuer := s.issuer.Handler()
		for _, path := range []string{oidc.DiscoveryPath, oidc.KeysPath, oidc.TokenPath} {
			mux.Handle("GET "+path, issuer)
		}
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.db.Ping(r.Context()); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok\n")
	})
	// Timeouts protect against slow clients holding connections open.
	return &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
}

// watchdog tells systemd the daemon is alive, but only while the database
// answers: a daemon that cannot reach its state is not healthy, and
// systemd should restart it.
func (s *Server) watchdog(ctx context.Context) {
	interval := systemd.WatchdogInterval()
	if interval == 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(ctx, interval/2)
			err := s.db.Ping(pingCtx)
			cancel()
			if err != nil {
				s.logger.Error("health check failed; not feeding the watchdog", "err", err)
				continue
			}
			s.notify(systemd.Watchdog)
		}
	}
}

func (s *Server) notify(message string) {
	if _, err := systemd.Notify(message); err != nil {
		s.logger.Warn("systemd notify failed", "message", message, "err", err)
	}
}

// goDone runs fn in a goroutine and returns a channel closed when it returns.
func goDone(fn func()) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	return done
}

// logWriter sends command output (for example a rollback's restart
// command during recovery) to the daemon log, one entry per write.
type logWriter struct{ logger *slog.Logger }

func (w logWriter) Write(p []byte) (int, error) {
	if text := strings.TrimSpace(string(p)); text != "" {
		w.logger.Info("command output", "output", text)
	}
	return len(p), nil
}
