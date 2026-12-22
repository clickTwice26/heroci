package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/store"
)

func event(kind string) store.Event {
	return store.Event{ID: 7, Kind: kind, Env: "production", Detail: "health check failed", At: 1000,
		Run: store.Run{ID: 42, Repo: "acme/app", Ref: "<!channel> @everyone", SHA: "abc1234def"}}
}

// receive starts a server that answers status and returns what it got.
func receive(t *testing.T, status int) (url string, got *http.Request, body *[]byte) {
	t.Helper()
	got, body = &http.Request{}, new([]byte)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*body, _ = io.ReadAll(r.Body)
		got.Header = r.Header
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, "no_team")
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/secret-token", got, body
}

func TestSlackAndDiscordCannotMentionEveryone(t *testing.T) {
	url, _, body := receive(t, http.StatusOK)
	if err := (Slack{url}).Send(context.Background(), event(store.EventDeployRolledBack)); err != nil {
		t.Fatal(err)
	}
	var slack struct{ Text string }
	if err := json.Unmarshal(*body, &slack); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(slack.Text, "acme/app: deploy to production was rolled back\n") ||
		!strings.Contains(slack.Text, "&lt;!channel&gt;") || !strings.Contains(slack.Text, "hero logs 42") {
		t.Errorf("slack text = %q", slack.Text)
	}

	if err := (Discord{url}).Send(context.Background(), event(store.EventRunFailed)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(*body), `"allowed_mentions":{"parse":[]}`) {
		t.Errorf("discord body = %s", *body)
	}
}

func TestWebhookIsSigned(t *testing.T) {
	url, got, body := receive(t, http.StatusAccepted)
	if err := (Webhook{URL: url, Secret: []byte("key")}).Send(context.Background(), event(store.EventApprovalWaiting)); err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, []byte("key"))
	mac.Write(*body)
	if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); got.Header.Get("X-Hero-Signature-256") != want {
		t.Errorf("signature = %q, want %q", got.Header.Get("X-Hero-Signature-256"), want)
	}
	var p Payload
	if err := json.Unmarshal(*body, &p); err != nil {
		t.Fatal(err)
	}
	if p.ID != 7 || p.Event != "approval_waiting" || p.Run != 42 || p.Env != "production" ||
		!strings.Contains(p.Text, "hero approve 42 --env production") {
		t.Errorf("payload = %+v", p)
	}
}

func TestErrorsNeverShowTheURL(t *testing.T) {
	refused, _, _ := receive(t, http.StatusNotFound)
	redirect, _, _ := receive(t, http.StatusFound)
	for name, url := range map[string]string{
		"refused":     refused,
		"redirect":    redirect,
		"unreachable": "http://127.0.0.1:1/secret-token",
		"invalid":     "http://%zz/secret-token",
	} {
		err := Slack{url}.Send(context.Background(), event(store.EventRunFailed))
		if err == nil || strings.Contains(err.Error(), "secret-token") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestLongDetailIsCut(t *testing.T) {
	e := event(store.EventRunFailed)
	e.Detail = strings.Repeat("é", 5000)
	if n := len([]rune(text(e))); n > 1000 {
		t.Errorf("message has %d characters", n)
	}
}
