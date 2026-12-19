package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/github"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

func TestCompare(t *testing.T) {
	// GitHub Actions passed on aaa, failed on bbb, and is still running on ccc.
	answers := map[string]string{
		"aaa": `{"check_runs": [{"name": "test", "status": "completed", "conclusion": "success",
			"started_at": "2026-12-19T10:00:00Z", "completed_at": "2026-12-19T10:02:00Z", "app": {"slug": "github-actions"}}]}`,
		"bbb": `{"check_runs": [{"name": "lint", "status": "completed", "conclusion": "failure", "app": {"slug": "github-actions"}},
			{"name": "test", "status": "completed", "conclusion": "skipped", "app": {"slug": "github-actions"}}]}`,
		"ccc": `{"check_runs": [{"name": "test", "status": "in_progress", "app": {"slug": "github-actions"}}]}`,
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(r.URL.Path, "/") // /repos/acme/app/commits/<sha>/check-runs
		_, _ = w.Write([]byte(answers[parts[5]]))
	}))
	defer gh.Close()

	e := newAPIEnv(t)
	e.api.cfg.GitHub = &GitHub{APIURL: gh.URL, tokens: github.StaticToken("t")}
	ctx := context.Background()
	for _, run := range []struct {
		sha string
		end state.Run
	}{{"aaa", state.Success}, {"bbb", state.Success}, {"aaa", state.Failed}, {"ccc", state.Success}} {
		if _, err := e.db.CreateRun(ctx, store.NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: run.sha}, "test"); err != nil {
			t.Fatal(err)
		}
		claimed := e.start(t)
		e.finish(t, claimed.ID, run.end)
	}

	var got []Comparison
	if err := e.call(t, "runs.compare", CompareParams{Repo: "acme/app"}, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].SHA != "ccc" || got[1].SHA != "aaa" || got[2].SHA != "bbb" {
		t.Fatalf("commits = %+v", got)
	}
	// aaa: the newest heroci run (failed) is the one compared.
	if got[1].Hero.State != state.Failed || got[1].GitHub.State != "success" || got[1].GitHub.Seconds != 120 || got[1].Agree != "no" {
		t.Errorf("aaa = %+v", got[1])
	}
	if got[2].GitHub.State != "failure" || !slices.Equal(got[2].GitHub.Failed, []string{"lint"}) || got[2].Agree != "no" {
		t.Errorf("bbb = %+v", got[2])
	}
	if got[0].GitHub.State != "pending" || got[0].Agree != "" {
		t.Errorf("ccc = %+v", got[0])
	}
}

func TestCompareErrors(t *testing.T) {
	e := newAPIEnv(t)
	for name, p := range map[string]CompareParams{"unknown repo": {Repo: "acme/nope"}, "no github section": {Repo: "acme/app"}} {
		err := e.call(t, "runs.compare", p, nil)
		if code, _ := errcode.Of(err); code != errcode.ServerConfig {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// GitHub being down is shown per commit, not as a failed request.
	e.api.cfg.GitHub = &GitHub{APIURL: "http://127.0.0.1:1", tokens: github.StaticToken("t")}
	e.queue(t, "acme/app")
	var got []Comparison
	if err := e.call(t, "runs.compare", CompareParams{Repo: "acme/app"}, &got); err != nil || len(got) != 1 || got[0].GitHub.Error == "" {
		t.Errorf("GitHub down: %+v, %v", got, err)
	}
}

func TestSummarizeNoChecks(t *testing.T) {
	if r := summarize(nil); r.State != "none" {
		t.Errorf("no checks = %+v", r)
	}
	done := github.CheckResult{Status: github.CheckCompleted, Conclusion: "neutral", StartedAt: time.Now()}
	if r := summarize([]github.CheckResult{done}); r.State != "success" {
		t.Errorf("neutral = %+v", r)
	}
}
