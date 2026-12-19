package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestChecks(t *testing.T) {
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-token" {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		body["_call"] = r.Method + " " + r.URL.Path
		got = append(got, body)
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"id": 5}`))
		}
	}))
	defer srv.Close()

	api := &API{BaseURL: srv.URL, Tokens: StaticToken("secret-token")}
	ctx := context.Background()
	id, err := api.CreateCheck(ctx, "acme/app", Check{Name: "heroci", HeadSHA: "abc", Status: CheckQueued})
	if err != nil || id != 5 {
		t.Fatalf("create = %d, %v", id, err)
	}
	err = api.UpdateCheck(ctx, "acme/app", id, Check{Name: "heroci", HeadSHA: "abc", Status: CheckCompleted, Conclusion: ConclusionFailure,
		Output: &CheckOutput{Title: "failed", Summary: "x", Annotations: []Annotation{{Path: "a.go", StartLine: 3, EndLine: 3, Level: "failure", Message: "boom"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0]["_call"] != "POST /repos/acme/app/check-runs" || got[0]["head_sha"] != "abc" {
		t.Errorf("create body = %v", got[0])
	}
	if got[1]["_call"] != "PATCH /repos/acme/app/check-runs/5" || got[1]["head_sha"] != nil || got[1]["conclusion"] != "failure" {
		t.Errorf("update body = %v", got[1])
	}

	bad := &API{BaseURL: srv.URL, Tokens: StaticToken("wrong")}
	if _, err := bad.CreateCheck(ctx, "acme/app", Check{}); err == nil || Temporary(err) {
		t.Errorf("bad credentials: %v (temporary %v)", err, Temporary(err))
	}
}

func TestCommitChecks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/app/commits/abc123/check-runs" || r.URL.Query().Get("filter") != "latest" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"total_count": 2, "check_runs": [
			{"name": "test (1.27)", "status": "completed", "conclusion": "success",
			 "started_at": "2026-12-19T10:00:00Z", "completed_at": "2026-12-19T10:03:00Z", "app": {"slug": "github-actions"}},
			{"name": "heroci", "status": "completed", "conclusion": "failure", "app": {"slug": "heroci"}}]}`))
	}))
	defer srv.Close()

	api := &API{BaseURL: srv.URL, Tokens: StaticToken("t")}
	checks, err := api.CommitChecks(context.Background(), "acme/app", "abc123", ActionsApp)
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) != 1 || checks[0].Name != "test (1.27)" || checks[0].Conclusion != ConclusionSuccess ||
		checks[0].CompletedAt.Sub(checks[0].StartedAt).Minutes() != 3 || checks[0].App != ActionsApp {
		t.Errorf("checks = %+v", checks)
	}
}
