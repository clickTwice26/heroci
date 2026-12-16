package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// Badge colours, as on GitHub's own badges.
const (
	badgeGreen = "#2ea44f"
	badgeRed   = "#cb2431"
	badgeGrey  = "#6a737d"
)

// serveBadge handles GET /badge/{owner}/{name}.svg?branch=main: the result
// of the newest finished push run of the branch. Badges are public, so a
// repository must opt in with `badge: true`; any other request gets the
// same 404, which tells nothing about which repositories exist.
func (s *Server) serveBadge(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutSuffix(r.PathValue("name"), ".svg")
	repo := r.PathValue("owner") + "/" + name
	cfg := s.cfg.Repos[repo]
	if !ok || cfg == nil || !cfg.Badge {
		http.NotFound(w, r)
		return
	}
	branch := r.URL.Query().Get("branch")
	if branch == "" {
		branch = "main"
	}

	status, colour := "unknown", badgeGrey
	run, err := s.db.LatestFinishedPush(r.Context(), repo, branch)
	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	case run.State == state.Success:
		status, colour = "passing", badgeGreen
	case run.State == state.Failed:
		status, colour = "failing", badgeRed
	default:
		status = string(run.State)
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "max-age=60") // GitHub's image proxy honours it
	_, _ = fmt.Fprint(w, badgeSVG("heroci", status, colour))
}

// badgeSVG draws a two-part badge. Its text is never user input.
func badgeSVG(label, status, colour string) string {
	const charWidth, pad = 7, 10
	lw, sw := len(label)*charWidth+pad, len(status)*charWidth+pad
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%[1]d" height="20" role="img" aria-label="%[3]s: %[4]s">`+
		`<rect width="%[2]d" height="20" rx="3" fill="#555"/>`+
		`<rect x="%[2]d" width="%[5]d" height="20" rx="3" fill="%[6]s"/>`+
		`<rect x="%[2]d" width="4" height="20" fill="%[6]s"/>`+
		`<g fill="#fff" font-family="Verdana,DejaVu Sans,sans-serif" font-size="11">`+
		`<text x="%[7]d" y="14">%[3]s</text><text x="%[8]d" y="14">%[4]s</text></g></svg>`,
		lw+sw, lw, label, status, sw, colour, pad/2, lw+pad/2)
}
