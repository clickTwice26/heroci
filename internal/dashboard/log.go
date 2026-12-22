package dashboard

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"

	"github.com/clickTwice26/heroci/internal/server"
)

// ansi matches terminal colors and cursor moves, which a browser would
// show as garbage. The server sends whole lines, so none is cut in two.
var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// serveLog streams a run's log as plain text until the run finishes. It
// has its own connection: a connection serves one request at a time.
func (d *Dashboard) serveLog(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	client, err := d.connect(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer func() { _ = client.Close() }()

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	flush := http.NewResponseController(w).Flush
	_ = flush() // the browser sees the answer before the first line
	err = client.Stream(r.Context(), "runs.logs", server.LogsParams{ID: id, Follow: true}, func(raw json.RawMessage) error {
		var ev server.LogEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			return err
		}
		text := ansi.ReplaceAllString(ev.Text, "")
		if ev.Text == "" && ev.Attempt > 1 {
			text = fmt.Sprintf("──── attempt %d ────\n", ev.Attempt)
		}
		if _, err := io.WriteString(w, text); err != nil {
			return err
		}
		return flush()
	}, nil)
	if err != nil && r.Context().Err() == nil {
		_, _ = fmt.Fprintf(w, "\n[the log stopped: %v]\n", err)
	}
}
