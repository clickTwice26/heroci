package dashboard

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"net/http"
	"strconv"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
)

//go:embed assets
var assets embed.FS

const cookieName = "hero_dashboard"

// Dashboard serves the pages under /dashboard.
type Dashboard struct {
	server  string // shown on the pages
	client  *sharedClient
	connect Connect
	token   string
	now     func() time.Time
}

// New returns a dashboard of the server that connect reaches. name is the
// server as the user typed it.
func New(name string, connect Connect) *Dashboard {
	return &Dashboard{server: name, connect: connect, client: &sharedClient{connect: connect}, token: rand.Text(), now: time.Now}
}

// Path is where to open the dashboard. It carries a key made for this
// process, so other users of the same computer cannot read the pages.
func (d *Dashboard) Path() string { return "/dashboard?key=" + d.token }

// Handler returns the routes. The caller must refuse foreign Host headers,
// as handbook.Site does.
func (d *Dashboard) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /dashboard", d.serveOverview)
	mux.HandleFunc("GET /dashboard/runs/{id}", d.serveRun)
	mux.HandleFunc("GET /dashboard/runs/{id}/log", d.serveLog)
	mux.Handle("GET /dashboard/assets/", http.StripPrefix("/dashboard/", http.FileServerFS(assets)))
	return d.authorize(mux)
}

// authorize lets in requests with the key. The first one brings it in the
// URL; it moves to a cookie, so it does not stay in the address bar.
func (d *Dashboard) authorize(next http.Handler) http.Handler {
	valid := func(key string) bool { return subtle.ConstantTimeCompare([]byte(key), []byte(d.token)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if valid(r.URL.Query().Get("key")) {
			http.SetCookie(w, &http.Cookie{ //nolint:gosec // no Secure: it is plain http on 127.0.0.1
				Name: cookieName, Value: d.token, Path: "/dashboard", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
			return
		}
		if c, err := r.Cookie(cookieName); err != nil || !valid(c.Value) {
			http.Error(w, "Open the dashboard with the address that hero docs --dashboard printed.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// overview is the data of the first page.
type overview struct {
	Repo      string // only this repository; empty: all
	Approvals []store.Approval
	Envs      []store.Environment
	Runs      []store.Run
	Deploys   []store.Deploy
}

func (d *Dashboard) serveOverview(w http.ResponseWriter, r *http.Request) {
	o := overview{Repo: r.URL.Query().Get("repo")}
	for _, c := range []struct {
		method         string
		params, result any
	}{
		{"approvals.list", server.ApprovalsParams{}, &o.Approvals},
		{"environments.list", nil, &o.Envs},
		{"runs.list", store.RunFilter{Repo: o.Repo, Limit: 30}, &o.Runs},
		{"deploys.list", store.DeployFilter{Repo: o.Repo, Limit: 10}, &o.Deploys},
	} {
		if err := d.client.call(r.Context(), c.method, c.params, c.result); err != nil {
			d.fail(w, err)
			return
		}
	}
	d.render(w, http.StatusOK, "overview", "Dashboard", o)
}

func (d *Dashboard) serveRun(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var detail server.RunDetail
	if err := d.client.call(r.Context(), "runs.get", server.RunID{ID: id}, &detail); err != nil {
		d.fail(w, err)
		return
	}
	d.render(w, http.StatusOK, "run", "Run "+strconv.FormatInt(id, 10), detail)
}

// fail shows an error as a page.
func (d *Dashboard) fail(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway // the server behind us did not answer
	if code, _ := errcode.Of(err); code == errcode.RunNotFound {
		status = http.StatusNotFound
	}
	d.render(w, status, "error", "Error", err.Error())
}

func (d *Dashboard) render(w http.ResponseWriter, status int, name, title string, data any) {
	var b bytes.Buffer // so a failure halfway is an error, not half a page
	err := pages.ExecuteTemplate(&b, name, page{Title: title, Server: d.server, Now: d.now(), Data: data})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(b.Bytes())
}
