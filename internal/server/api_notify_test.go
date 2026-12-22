package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/doctor"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// hook is a webhook service that passes on the bodies it gets.
func hook(t *testing.T, status int) (urlFile string, bodies <-chan string) {
	t.Helper()
	got := make(chan string, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		w.WriteHeader(status)
		got <- string(data)
	}))
	t.Cleanup(srv.Close)
	return writeSecret(t, srv.URL), got
}

func TestAPINotify(t *testing.T) {
	e := newAPIEnv(t)
	good, bodies := hook(t, http.StatusOK)
	bad, _ := hook(t, http.StatusForbidden)
	e.api.cfg.Notify = map[string]*Notify{"bad": {Type: "slack", URLFile: bad}, "good": {Type: "webhook", URLFile: good}}
	if problems := e.api.cfg.validateNotify(); len(problems) > 0 {
		t.Fatal(problems)
	}

	if err := e.call(t, "notify.test", NotifyTestParams{Channel: "good"}, nil); err != nil {
		t.Fatal(err)
	}
	if body := <-bodies; !strings.Contains(body, "This channel works") {
		t.Errorf("test message = %s", body)
	}
	wantCode(t, e.call(t, "notify.test", NotifyTestParams{Channel: "bad"}, nil), errcode.Notify)
	wantCode(t, e.call(t, "notify.test", NotifyTestParams{Channel: "nobody"}, nil), errcode.Notify)

	failDelivery(t, e, "bad")
	var list []NotifyChannel
	if err := e.call(t, "notify.list", nil, &list); err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if list[0].Name != "bad" || list[0].Pending != 1 || list[0].LastError != "refused" || list[1].Type != "webhook" || list[1].LastError != "" {
		t.Errorf("list = %+v", list)
	}
	checks := e.api.doctor(context.Background())
	if c := checkNamed(checks, "notify bad"); c.Status != doctor.Warn || !strings.Contains(c.Fix, "hero notify test bad") {
		t.Errorf("doctor on the failing channel: %+v", c)
	}
	if c := checkNamed(checks, "notify good"); c.Status != doctor.OK {
		t.Errorf("doctor on the working channel: %+v", c)
	}
}

// failDelivery records a failed run whose notification was refused.
func failDelivery(t *testing.T, e *apiEnv, channel string) {
	t.Helper()
	ctx := context.Background()
	e.queue(t, "acme/app")
	e.finish(t, e.start(t).ID, state.Failed)
	events, err := e.db.UnqueuedEvents(ctx, 1)
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %v, %v", events, err)
	}
	if err := e.db.QueueEvent(ctx, events[0].ID, []string{channel}); err != nil {
		t.Fatal(err)
	}
	due, err := e.db.DueNotifications(ctx, channel, 1)
	if err != nil || len(due) != 1 {
		t.Fatalf("due = %v, %v", due, err)
	}
	if err := e.db.NotificationFailed(ctx, due[0].ID, time.Now().Add(time.Hour).UnixMilli(), "refused"); err != nil {
		t.Fatal(err)
	}
}

// TestServerNotifies runs a whole server: a failed run reaches the channel.
func TestServerNotifies(t *testing.T) {
	src, sha := gitRepo(t, "version: 1\njobs:\n  test:\n    steps: [{run: exit 3}]\n")
	urlFile, bodies := hook(t, http.StatusOK)
	yml := fmt.Sprintf("listen: 127.0.0.1:0\ndata_dir: %s\nshutdown_grace: 5s\nnotify:\n  team: { type: webhook, url_file: %s }\n", t.TempDir(), urlFile) + minimalServerConfig
	cfg, err := LoadConfig(writeConfig(t, strings.Replace(yml, "https://github.com/acme/app.git", src, 1), 0o600))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv, err := New(ctx, cfg, "test", quiet)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.db.CreateRun(ctx, store.NewRun{Repo: "acme/app", Event: "manual", Ref: "main", SHA: sha}, "test"); err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx) }()
	select {
	case body := <-bodies:
		if !strings.Contains(body, `"event":"run_failed"`) || !strings.Contains(body, sha) {
			t.Errorf("notification = %s", body)
		}
	case <-time.After(30 * time.Second):
		t.Error("no notification arrived")
	}
	cancel()
	if err := <-served; err != nil {
		t.Error(err)
	}
}
