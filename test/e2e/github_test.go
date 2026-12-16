package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/github"
)

// fakeGitHub records the latest state of each check run.
type fakeGitHub struct {
	mu     sync.Mutex
	checks map[int64]github.Check
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer e2e-token" {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return
	}
	var c github.Check
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		http.Error(w, `{"message":"bad body"}`, http.StatusBadRequest)
		return
	}
	var id int64
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/check-runs":
		id = int64(len(f.checks) + 1)
	case r.Method == http.MethodPatch:
		if _, err := fmt.Sscanf(r.URL.Path, "/repos/acme/app/check-runs/%d", &id); err != nil || f.checks[id].Name == "" {
			http.NotFound(w, r)
			return
		}
		c.HeadSHA = f.checks[id].HeadSHA
	default:
		http.NotFound(w, r)
		return
	}
	f.checks[id] = c
	_, _ = fmt.Fprintf(w, `{"id": %d}`, id)
}

func (f *fakeGitHub) check(id int64) github.Check {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checks[id]
}

func TestRunsShowOnGitHub(t *testing.T) {
	w := newWorld(t)
	fake := &fakeGitHub{checks: map[int64]github.Check{}}
	api := httptest.NewServer(fake)
	defer api.Close()

	token := filepath.Join(w.dir, "github-token")
	w.write(token, "e2e-token")
	cfgPath := filepath.Join(w.dir, "server.yml")
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	w.write(cfgPath, string(cfg)+fmt.Sprintf("github:\n  api_url: %s\n  token_file: %s\n", api.URL, token))
	w.serve()

	if code, out, errOut := w.hero("run", "--remote", "--repo", "acme/app", "--branch", "main"); code != 0 {
		t.Fatalf("run --remote: exit %d\n%s%s", code, out, errOut)
	}
	sha := w.runs()[0].SHA
	deadline := time.Now().Add(15 * time.Second)
	for {
		c := fake.check(1)
		if c.Status == github.CheckCompleted {
			if c.Conclusion != github.ConclusionSuccess || c.HeadSHA != sha || c.Name != "heroci" {
				t.Errorf("check = %+v", c)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("check never completed; last state %+v", c)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
