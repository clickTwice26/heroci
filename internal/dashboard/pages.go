package dashboard

import (
	"html/template"
	"time"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/view"
)

// page is what every template gets.
type page struct {
	Title  string
	Server string
	Now    time.Time
	Data   any
}

var pages = template.Must(template.New("").Funcs(template.FuncMap{
	"sha":       view.ShortSHA,
	"ago":       view.Ago,
	"took":      view.Took,
	"envStatus": view.EnvStatus,
	"envState":  envState,
	"final":     func(s state.Run) bool { return s.Final() },
	"clock":     func(ms int64) string { return time.UnixMilli(ms).Format(time.DateTime) },
}).ParseFS(assets, "assets/*.html"))

// envState picks the color of an environment's status.
func envState(e store.Environment) string {
	switch {
	case e.Frozen:
		return "frozen" // on purpose, so not a failure
	case view.EnvStatus(e) == "ok":
		return "success"
	}
	return "failed"
}
