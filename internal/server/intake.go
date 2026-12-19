package server

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/clickTwice26/heroci/internal/github"
	"github.com/clickTwice26/heroci/internal/inbox"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/store"
)

// maxWebhookBytes limits a delivery's size. Push events are far smaller.
const maxWebhookBytes = 5 << 20

// intake receives webhooks and turns them into queued runs.
type intake struct {
	cfg     *Config
	inbox   *inbox.Inbox
	db      *store.DB
	wake    func() // tells workers a run was queued
	logger  *slog.Logger
	pending chan struct{}
}

func newIntake(cfg *Config, in *inbox.Inbox, db *store.DB, wake func(), logger *slog.Logger) *intake {
	return &intake{cfg: cfg, inbox: in, db: db, wake: wake, logger: logger, pending: make(chan struct{}, 1)}
}

// ServeHTTP handles POST /webhook/github.
func (in *intake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBytes))
	if err != nil {
		http.Error(w, "body too large or unreadable", http.StatusRequestEntityTooLarge)
		return
	}
	id, event := r.Header.Get("X-GitHub-Delivery"), r.Header.Get("X-GitHub-Event")
	if id == "" || event == "" {
		http.Error(w, "missing X-GitHub-Delivery or X-GitHub-Event", http.StatusBadRequest)
		return
	}

	// Security: find the repository whose secret signed the body before
	// reading anything from the body.
	repo, ok := in.verify(body, r.Header.Get(github.SignatureHeader))
	if !ok {
		in.logger.Warn("webhook rejected: bad signature", "delivery", id, "remote", r.RemoteAddr)
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}

	switch event {
	case "ping":
		_, _ = io.WriteString(w, "pong\n")
	case "push", "pull_request":
		in.accept(w, id, event, repo, body)
	default:
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "event ignored\n")
	}
}

// verify returns the configured repository whose secret matches header.
func (in *intake) verify(body []byte, header string) (string, bool) {
	for _, name := range slices.Sorted(maps.Keys(in.cfg.Repos)) {
		if github.VerifySignature(in.cfg.Repos[name].Secret(), body, header) == nil {
			return name, true
		}
	}
	return "", false
}

// accept stores a delivery durably before answering.
func (in *intake) accept(w http.ResponseWriter, id, event, repo string, body []byte) {
	payloadRepo, err := repoOf(event, body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// A secret only vouches for its own repository.
	if payloadRepo != repo {
		http.Error(w, "payload repository does not match the signing secret", http.StatusUnauthorized)
		return
	}
	d := inbox.Delivery{ID: id, Event: event, Body: body, ReceivedAt: time.Now().UnixMilli()}
	if err := in.inbox.Save(d); err != nil {
		// Without a durable copy we must not say yes: GitHub will retry.
		in.logger.Error("save delivery", "delivery", id, "err", err)
		http.Error(w, "could not store delivery", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	_, _ = io.WriteString(w, "accepted\n")
	in.notify()
}

// notify wakes the processor. It never blocks.
func (in *intake) notify() {
	select {
	case in.pending <- struct{}{}:
	default:
	}
}

// processLoop turns saved deliveries into runs until ctx is done. It also
// processes, at start, whatever a crash left in the inbox.
func (in *intake) processLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Minute) // safety net if a notify is missed
	defer ticker.Stop()
	for {
		in.processPending(ctx)
		select {
		case <-ctx.Done():
			return
		case <-in.pending:
		case <-ticker.C:
		}
	}
}

func (in *intake) processPending(ctx context.Context) {
	deliveries, err := in.inbox.Pending()
	if err != nil {
		in.logger.Error("read inbox", "err", err)
		return
	}
	for _, d := range deliveries {
		if err := in.process(ctx, d); err != nil {
			// The file stays in the inbox; the next pass retries it.
			in.logger.Error("process delivery", "delivery", d.ID, "err", err)
			return
		}
	}
}

// process records one delivery and queues its run. Safe to repeat: the
// store records each delivery ID once.
func (in *intake) process(ctx context.Context, d inbox.Delivery) error {
	runs, result := in.runsFor(d)
	ids, duplicate, err := in.db.AcceptDelivery(ctx, store.Delivery{
		ID: d.ID, Event: d.Event, ReceivedAt: d.ReceivedAt, Result: result,
	}, runs)
	if err != nil {
		return err
	}
	if err := in.inbox.Done(d.ID); err != nil {
		return err
	}
	in.logger.Info("delivery processed", "delivery", d.ID, "result", result, "runs", ids, "duplicate", duplicate)
	if len(ids) > 0 {
		in.wake()
	}
	return nil
}

// repoOf returns the repository an event is about.
func repoOf(event string, body []byte) (string, error) {
	if event == pipeline.EventPullRequest {
		pr, err := github.ParsePullRequest(body)
		return pr.Repo.FullName, err
	}
	push, err := github.ParsePush(body)
	return push.Repo.FullName, err
}

// runsFor decides what a delivery should start.
func (in *intake) runsFor(d inbox.Delivery) ([]store.NewRun, string) {
	if d.Event == pipeline.EventPullRequest {
		return in.pullRequestRuns(d.Body)
	}
	push, err := github.ParsePush(d.Body)
	switch {
	case err != nil:
		return nil, "ignored: invalid payload"
	case in.cfg.Repos[push.Repo.FullName] == nil:
		return nil, "ignored: repository no longer configured"
	case !push.Buildable():
		return nil, "ignored: deletion"
	case push.Tag() != "":
		return []store.NewRun{{Repo: push.Repo.FullName, Event: pipeline.EventTag, Ref: push.Tag(), SHA: push.Commit()}}, "queued"
	}
	return []store.NewRun{{
		Repo: push.Repo.FullName, Event: pipeline.EventPush, Ref: push.Branch(), SHA: push.After, Before: push.Before,
	}}, "queued"
}

func (in *intake) pullRequestRuns(body []byte) ([]store.NewRun, string) {
	pr, err := github.ParsePullRequest(body)
	switch {
	case err != nil:
		return nil, "ignored: invalid payload"
	case in.cfg.Repos[pr.Repo.FullName] == nil:
		return nil, "ignored: repository no longer configured"
	case !pr.NewCode():
		return nil, "ignored: pull request " + pr.Action
	case pr.FromFork():
		// Security: building it would run a stranger's code on this server.
		return nil, "ignored: pull requests from forks are not built"
	}
	return []store.NewRun{{
		Repo: pr.Repo.FullName, Event: pipeline.EventPullRequest,
		Ref: pr.PR.Head.Ref, Base: pr.PR.Base.Ref, PR: pr.Number, SHA: pr.PR.Head.SHA,
	}}, "queued"
}
