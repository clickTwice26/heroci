package handbook

import (
	"embed"
	"encoding/json"
	"html/template"
	"net"
	"net/http"
	"strconv"
	"strings"
)

//go:embed assets
var assets embed.FS

var pageTemplate = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Page.Title}} · heroci docs</title>
<link rel="stylesheet" href="/assets/style.css">
<link rel="alternate" type="text/markdown" href="/docs/{{.Page.Slug}}.md">
</head>
<body>
<div class="layout">
<nav>
  <a class="brand" href="/">heroci</a><span class="version">{{.Version}}</span>
  {{- if .Dashboard}}
  <a class="dashboard-link" href="/dashboard">Dashboard</a>
  {{- end}}
  <input id="search" type="search" placeholder="Search the docs" aria-label="Search the docs" autocomplete="off">
  <ul id="results"></ul>
  <ul>
  {{- range .Pages}}
    <li><a href="/docs/{{.Slug}}"{{if eq .Slug $.Page.Slug}} class="current" aria-current="page"{{end}}>{{.Title}}</a></li>
  {{- end}}
  </ul>
  <p class="machine">For AI agents: <a href="/llms.txt">llms.txt</a> ·
    <a href="/docs/{{.Page.Slug}}.md">this page as Markdown</a></p>
</nav>
<main>
{{.Body}}
</main>
</div>
<script src="/assets/app.js"></script>
</body>
</html>
`))

// Site serves the book as a web UI for people, and as Markdown, JSON and
// llms.txt for machines.
type Site struct {
	Book    *Book
	Version string
	Port    int // the port it listens on, for the Host check
	// Dashboard, if set, is served under /dashboard and linked from every page.
	Dashboard http.Handler
}

// Handler returns the routes of the docs site.
func (s *Site) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/docs/"+s.Book.pages[0].Slug, http.StatusFound)
	})
	mux.HandleFunc("GET /docs/{page}", s.servePage)
	mux.HandleFunc("GET /api/search", s.serveSearch)
	mux.HandleFunc("GET /api/pages", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, s.Book.Pages()) })
	mux.HandleFunc("GET /llms.txt", func(w http.ResponseWriter, r *http.Request) {
		writeText(w, "text/plain", s.Book.LLMsTxt("http://"+r.Host, s.Version))
	})
	mux.HandleFunc("GET /llms-full.txt", func(w http.ResponseWriter, _ *http.Request) {
		writeText(w, "text/plain", s.Book.LLMsFullTxt(s.Version))
	})
	if s.Dashboard != nil {
		mux.Handle("GET /dashboard", s.Dashboard)
		mux.Handle("GET /dashboard/", s.Dashboard)
	}
	mux.Handle("GET /assets/", http.FileServerFS(assets))
	return s.guard(mux)
}

// guard refuses requests whose Host is not this machine (a web page could
// otherwise point a DNS name at 127.0.0.1 and read the docs server: DNS
// rebinding), and forbids scripts other than the site's own.
func (s *Site) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port, err := net.SplitHostPort(r.Host)
		if err != nil || port != strconv.Itoa(s.Port) || (host != "127.0.0.1" && host != "localhost" && host != "::1") {
			http.Error(w, "the docs server only answers http://127.0.0.1", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (s *Site) servePage(w http.ResponseWriter, r *http.Request) {
	slug, raw := strings.CutSuffix(r.PathValue("page"), ".md")
	page, ok := s.Book.Page(slug)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if raw {
		writeText(w, "text/markdown", page.Markdown)
		return
	}
	body, err := HTML(page)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pageTemplate.Execute(w, map[string]any{
		"Page": page, "Pages": s.Book.pages, "Version": s.Version, "Dashboard": s.Dashboard != nil,
		"Body": template.HTML(body), //nolint:gosec // goldmark's safe output (ADR 0004)
	})
}

func (s *Site) serveSearch(w http.ResponseWriter, r *http.Request) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit <= 0 || limit > 50 {
		limit = 10
	}
	results := s.Book.Search(r.URL.Query().Get("q"), limit)
	if results == nil {
		results = []Result{}
	}
	writeJSON(w, results)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeText(w http.ResponseWriter, contentType, text string) {
	w.Header().Set("Content-Type", contentType+"; charset=utf-8")
	_, _ = w.Write([]byte(text))
}
