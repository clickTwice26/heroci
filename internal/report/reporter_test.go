package report

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/github"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/worker"
)

// fakeChecks records check runs; while down is true it answers 502.
type fakeChecks struct {
	mu     sync.Mutex
	down   bool
	checks map[string]github.Check // by "METHOD path"
	calls  []string
}

func (f *fakeChecks) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		http.Error(w, `{"message":"Bad Gateway"}`, http.StatusBadGateway)
		return
	}
	var c github.Check
	_ = json.NewDecoder(r.Body).Decode(&c)
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	f.checks[r.Method] = c
	if r.Method == http.MethodPost {
		_, _ = io.WriteString(w, `{"id": 31}`)
	}
}

func newReporter(t *testing.T) (*Reporter, *fakeChecks) {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	fake := &fakeChecks{checks: map[string]github.Check{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return &Reporter{
		DB:      db,
		API:     &github.API{BaseURL: srv.URL, Tokens: github.StaticToken("t")},
		LogDir:  t.TempDir(),
		WorkDir: "/srv/work",
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, fake
}

func TestReporterFollowsARun(t *testing.T) {
	ctx := context.Background()
	r, fake := newReporter(t)
	id, _ := r.DB.CreateRun(ctx, store.NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: "abc"}, "test")

	r.DeliverDue(ctx)
	if c := fake.checks["POST"]; c.Status != github.CheckQueued || c.HeadSHA != "abc" || c.Name != CheckName {
		t.Fatalf("created check = %+v", c)
	}

	// The run fails while GitHub is down; the report waits and retries.
	_ = r.DB.MoveRun(ctx, id, store.Move{From: state.Queued, To: state.Running, Actor: "test"})
	logPath := worker.LogPath(r.LogDir, id, 1)
	_ = os.MkdirAll(filepath.Dir(logPath), 0o750)
	_ = os.WriteFile(logPath, []byte("test | /srv/work/1/pkg/a.go:7:2: undefined: x\ntest | FAIL\n"), 0o600)
	_ = r.DB.MoveRun(ctx, id, store.Move{From: state.Running, To: state.Failed, Actor: "test", Reason: "failed jobs: test"})
	fake.down = true
	r.now = func() time.Time { return time.Now().Add(-time.Hour) } // so the retry is due at once
	r.DeliverDue(ctx)
	due, _ := r.DB.DueReports(ctx, 10)
	if len(due) != 1 || due[0].Attempts != 1 || len(fake.calls) != 1 {
		t.Fatalf("after a failure: due %+v, calls %v", due, fake.calls)
	}

	fake.down = false
	r.DeliverDue(ctx)
	c := fake.checks["PATCH"]
	if fake.calls[len(fake.calls)-1] != "PATCH /repos/acme/app/check-runs/31" || c.Conclusion != github.ConclusionFailure {
		t.Fatalf("calls %v, final check %+v", fake.calls, c)
	}
	if c.Output == nil || len(c.Output.Annotations) != 1 || c.Output.Annotations[0].Path != "pkg/a.go" ||
		!strings.Contains(c.Output.Summary, "test | FAIL") || !strings.Contains(c.Output.Title, "failed jobs: test") {
		t.Errorf("output = %+v", c.Output)
	}
}

func TestReporterDropsWhenOff(t *testing.T) {
	ctx := context.Background()
	r, fake := newReporter(t)
	r.Enabled = func(repo string) bool { return repo == "acme/app" }
	_, _ = r.DB.CreateRun(ctx, store.NewRun{Repo: "acme/other", Event: "push", Ref: "main", SHA: "abc"}, "test")
	r.DeliverDue(ctx)
	if due, _ := r.DB.DueReports(ctx, 10); len(due) != 0 || len(fake.calls) != 0 {
		t.Errorf("due %+v, calls %v", due, fake.calls)
	}
}

func TestRetryAt(t *testing.T) {
	now := time.Now()
	fresh := store.Report{Created: now.UnixMilli()}
	if at := retryAt(fresh, &github.Error{Status: 502}, now); at < now.Add(firstBackoff).UnixMilli() {
		t.Errorf("first retry at +%v", time.UnixMilli(at).Sub(now))
	}
	if at := retryAt(store.Report{Attempts: 30, Created: now.UnixMilli()}, &github.Error{Status: 502}, now); at > now.Add(maxBackoff*6/5+time.Second).UnixMilli() {
		t.Errorf("backoff not capped: +%v", time.UnixMilli(at).Sub(now))
	}
	if retryAt(fresh, &github.Error{Status: 422}, now) != 0 {
		t.Error("permanent error retried")
	}
	old := store.Report{Created: now.Add(-25 * time.Hour).UnixMilli()}
	if retryAt(old, &github.Error{Status: 502}, now) != 0 {
		t.Error("day-old report retried")
	}
}
