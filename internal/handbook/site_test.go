package handbook

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func get(t *testing.T, h http.Handler, host, path string) (int, http.Header, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = host
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, rec.Header(), string(body)
}

func TestSite(t *testing.T) {
	h := (&Site{Book: testBook(t), Version: "v9", Port: 7777}).Handler()
	const host = "127.0.0.1:7777"

	code, header, body := get(t, h, host, "/docs/deploy")
	if code != 200 || !strings.Contains(body, `<h2 id="health-checks">`) || !strings.Contains(body, `class="current"`) {
		t.Errorf("page: %d\n%s", code, body)
	}
	if !strings.Contains(header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Errorf("no CSP: %v", header)
	}
	if code, header, body := get(t, h, host, "/docs/deploy.md"); code != 200 || !strings.HasPrefix(body, "# Deploys") ||
		!strings.HasPrefix(header.Get("Content-Type"), "text/markdown") {
		t.Errorf("raw page: %d %v", code, header)
	}
	if code, header, _ := get(t, h, host, "/"); code != http.StatusFound || header.Get("Location") != "/docs/deploy" {
		t.Errorf("home: %d %v", code, header)
	}
	if code, _, _ := get(t, h, host, "/docs/nope"); code != 404 {
		t.Errorf("missing page: %d", code)
	}

	_, _, body = get(t, h, host, "/api/search?q=health")
	var results []Result
	if err := json.Unmarshal([]byte(body), &results); err != nil || len(results) == 0 || results[0].Slug != "deploy" {
		t.Errorf("search: %s", body)
	}
	if _, _, body := get(t, h, host, "/api/search?q="); strings.TrimSpace(body) != "[]" {
		t.Errorf("empty search: %s", body)
	}
	if _, _, body := get(t, h, host, "/llms.txt"); !strings.Contains(body, "(http://127.0.0.1:7777/docs/server.md)") {
		t.Errorf("llms.txt: %s", body)
	}
	if code, _, body := get(t, h, host, "/assets/app.js"); code != 200 || !strings.Contains(body, "textContent") {
		t.Errorf("asset: %d", code)
	}
}

func TestSiteRefusesOtherHosts(t *testing.T) {
	h := (&Site{Book: testBook(t), Port: 7777}).Handler()
	for _, host := range []string{"evil.example.com:7777", "127.0.0.1:8080", "127.0.0.1"} {
		if code, _, _ := get(t, h, host, "/docs/deploy"); code != http.StatusForbidden {
			t.Errorf("host %s: %d", host, code)
		}
	}
	if code, _, _ := get(t, h, "localhost:7777", "/docs/deploy"); code != 200 {
		t.Errorf("localhost refused: %d", code)
	}
}
