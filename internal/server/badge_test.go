package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

func TestBadge(t *testing.T) {
	ctx := context.Background()
	e := newIntakeEnv(t)
	e.intake.cfg.Repos["acme/app"].Badge = true
	s := &Server{cfg: e.intake.cfg, db: e.db}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /badge/{owner}/{name}", s.serveBadge)
	get := func(path string) (int, string) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Code, rec.Body.String()
	}

	if code, body := get("/badge/acme/app.svg"); code != http.StatusOK || !strings.Contains(body, "unknown") {
		t.Errorf("no runs: %d %s", code, body)
	}
	finish := func(ref string, to state.Run) {
		id, _ := e.db.CreateRun(ctx, store.NewRun{Repo: "acme/app", Event: "push", Ref: ref, SHA: "abc"}, "test")
		_ = e.db.MoveRun(ctx, id, store.Move{From: state.Queued, To: state.Running, Actor: "test"})
		_ = e.db.MoveRun(ctx, id, store.Move{From: state.Running, To: to, Actor: "test"})
	}
	finish("main", state.Failed)
	finish("dev", state.Success)
	if _, body := get("/badge/acme/app.svg"); !strings.Contains(body, "failing") || !strings.Contains(body, badgeRed) {
		t.Errorf("main: %s", body)
	}
	if _, body := get("/badge/acme/app.svg?branch=dev"); !strings.Contains(body, "passing") {
		t.Errorf("dev: %s", body)
	}

	for _, path := range []string{"/badge/acme/other.svg", "/badge/acme/app.png"} {
		if code, _ := get(path); code != http.StatusNotFound {
			t.Errorf("%s: %d", path, code)
		}
	}
	e.intake.cfg.Repos["acme/app"].Badge = false
	if code, _ := get("/badge/acme/app.svg"); code != http.StatusNotFound {
		t.Errorf("badge served without opting in: %d", code)
	}
}
