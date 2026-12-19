package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/github"
	"github.com/clickTwice26/heroci/internal/inbox"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

type intakeEnv struct {
	intake *intake
	db     *store.DB
	inbox  *inbox.Inbox
	secret []byte
	wakes  int
}

func newIntakeEnv(t *testing.T) *intakeEnv {
	t.Helper()
	cfg, err := LoadConfig(writeConfig(t, minimalServerConfig, 0o600))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	db, err := store.Open(context.Background(), filepath.Join(dir, "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	in, err := inbox.Open(filepath.Join(dir, "inbox"))
	if err != nil {
		t.Fatal(err)
	}
	e := &intakeEnv{db: db, inbox: in, secret: cfg.Repos["acme/app"].Secret()}
	e.intake = newIntake(cfg, in, db, func() { e.wakes++ }, quiet)
	return e
}

func pushBody(repo, ref, sha string) string {
	return fmt.Sprintf(`{"ref":%q,"before":"b4","after":%q,"repository":{"full_name":%q,"clone_url":"x"}}`, ref, sha, repo)
}

// post sends a webhook signed with secret and returns the status code.
func (e *intakeEnv) post(t *testing.T, id, event, body string, secret []byte) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhook/github", strings.NewReader(body))
	req.Header.Set("X-GitHub-Delivery", id)
	req.Header.Set("X-GitHub-Event", event)
	req.Header.Set(github.SignatureHeader, github.Sign(secret, []byte(body)))
	rec := httptest.NewRecorder()
	e.intake.ServeHTTP(rec, req)
	return rec.Code
}

func TestWebhookResponses(t *testing.T) {
	e := newIntakeEnv(t)
	good := pushBody("acme/app", "refs/heads/main", "abc123")

	tests := []struct {
		name   string
		id     string
		event  string
		body   string
		secret []byte
		want   int
	}{
		{"push accepted", "d-1", "push", good, e.secret, http.StatusAccepted},
		{"ping", "d-2", "ping", `{"zen":"hi"}`, e.secret, http.StatusOK},
		{"other event ignored", "d-3", "issues", `{}`, e.secret, http.StatusAccepted},
		{"wrong secret", "d-4", "push", good, []byte("wrong-secret-wrong-secret"), http.StatusUnauthorized},
		{"secret of another repo", "d-5", "push", pushBody("acme/other", "refs/heads/main", "abc"), e.secret, http.StatusUnauthorized},
		{"missing delivery id", "", "push", good, e.secret, http.StatusBadRequest},
		{"not a push payload", "d-6", "push", `{"ref":""}`, e.secret, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := e.post(t, tt.id, tt.event, tt.body, tt.secret); got != tt.want {
				t.Errorf("status = %d, want %d", got, tt.want)
			}
		})
	}

	pending, _ := e.inbox.Pending()
	if len(pending) != 1 || pending[0].ID != "d-1" {
		t.Errorf("inbox = %+v, want only the accepted push", pending)
	}
}

func TestWebhookRejectsGET(t *testing.T) {
	e := newIntakeEnv(t)
	rec := httptest.NewRecorder()
	e.intake.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/webhook/github", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestProcessingQueuesRunsOnce(t *testing.T) {
	ctx := context.Background()
	e := newIntakeEnv(t)
	e.post(t, "d-1", "push", pushBody("acme/app", "refs/heads/main", "abc123"), e.secret)
	e.post(t, "d-2", "push", pushBody("acme/app", "refs/tags/v1", "abc123"), e.secret)

	e.intake.processPending(ctx)
	// GitHub redelivers d-1; a second pass must not queue it again.
	e.post(t, "d-1", "push", pushBody("acme/app", "refs/heads/main", "abc123"), e.secret)
	e.intake.processPending(ctx)

	queued, err := e.db.RunsInState(ctx, state.Queued)
	if err != nil || len(queued) != 2 {
		t.Fatalf("queued runs = %+v, %v; want the push and the tag", queued, err)
	}
	if r := queued[1]; r.Event != "tag" || r.Ref != "v1" || r.SHA != "abc123" {
		t.Errorf("tag run = %+v", r)
	}
	if r := queued[0]; r.Repo != "acme/app" || r.Ref != "main" || r.SHA != "abc123" || r.Before != "b4" || r.Event != "push" {
		t.Errorf("run = %+v", r)
	}
	if pending, _ := e.inbox.Pending(); len(pending) != 0 {
		t.Errorf("inbox not emptied: %+v", pending)
	}
	if e.wakes != 2 {
		t.Errorf("workers woken %d times, want 1", e.wakes)
	}
}

func TestProcessingReplaysInboxLeftByCrash(t *testing.T) {
	ctx := context.Background()
	e := newIntakeEnv(t)
	// Saved and acknowledged, then heroci died before processing.
	body := pushBody("acme/app", "refs/heads/main", "def456")
	if err := e.inbox.Save(inbox.Delivery{ID: "d-9", Event: "push", Body: []byte(body), ReceivedAt: 1}); err != nil {
		t.Fatal(err)
	}

	e.intake.processPending(ctx) // what startup does
	queued, _ := e.db.RunsInState(ctx, state.Queued)
	if len(queued) != 1 || queued[0].SHA != "def456" {
		t.Errorf("queued = %+v", queued)
	}
}

func TestProcessLoopHandlesNewDeliveries(t *testing.T) {
	e := newIntakeEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.intake.processLoop(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	e.post(t, "d-1", "push", pushBody("acme/app", "refs/heads/main", "abc123"), e.secret)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if queued, _ := e.db.RunsInState(context.Background(), state.Queued); len(queued) == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the processor did not queue the run")
}

func prBody(action, headRepo string, number int) string {
	return fmt.Sprintf(`{"action":%q,"number":%d,
		"pull_request":{"head":{"ref":"feature","sha":"f00d%d","repo":{"full_name":%q}},"base":{"ref":"main"}},
		"repository":{"full_name":"acme/app"}}`, action, number, number, headRepo)
}

func TestPullRequestWebhooks(t *testing.T) {
	ctx := context.Background()
	e := newIntakeEnv(t)
	for i, body := range []string{
		prBody("opened", "acme/app", 1),
		prBody("synchronize", "acme/app", 2),
		prBody("closed", "acme/app", 3),     // no new code
		prBody("opened", "stranger/app", 4), // a fork
		prBody("labeled", "acme/app", 5),    // no new code
	} {
		if code := e.post(t, fmt.Sprintf("pr-%d", i), "pull_request", body, e.secret); code != http.StatusAccepted {
			t.Fatalf("delivery %d: status %d", i, code)
		}
	}
	e.intake.processPending(ctx)

	queued, _ := e.db.RunsInState(ctx, state.Queued)
	if len(queued) != 2 {
		t.Fatalf("queued = %+v, want the opened and synchronized PRs", queued)
	}
	if r := queued[0]; r.Event != "pull_request" || r.Ref != "feature" || r.Base != "main" || r.PR != 1 || r.SHA != "f00d1" {
		t.Errorf("run = %+v", r)
	}
}
