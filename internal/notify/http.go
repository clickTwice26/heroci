package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/store"
)

// sendTimeout limits one delivery, so a hanging service is a failed one.
const sendTimeout = 15 * time.Second

// Channel delivers events to one place. Its errors never contain secrets.
type Channel interface {
	Send(ctx context.Context, e store.Event) error
}

// Slack posts to a Slack incoming webhook.
type Slack struct{ URL string }

// Send implements Channel.
func (s Slack) Send(ctx context.Context, e store.Event) error {
	// Escaped as Slack asks. It also means a branch named "<!channel>"
	// cannot call everyone.
	escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return post(ctx, s.URL, nil, map[string]any{"text": escape.Replace(text(e))})
}

// Discord posts to a Discord webhook.
type Discord struct{ URL string }

// Send implements Channel.
func (d Discord) Send(ctx context.Context, e store.Event) error {
	return post(ctx, d.URL, nil, map[string]any{
		"content": text(e),
		// A branch named "@everyone" must not call everyone.
		"allowed_mentions": map[string]any{"parse": []string{}},
	})
}

// Webhook posts events as JSON to any URL.
type Webhook struct {
	URL    string
	Secret []byte // signs the body in X-Hero-Signature-256; optional
}

// Payload is the JSON body a Webhook posts.
type Payload struct {
	ID     int64  `json:"id"` // the same if an event is sent twice
	Event  string `json:"event"`
	Repo   string `json:"repo"`
	Run    int64  `json:"run"`
	Ref    string `json:"ref"`
	SHA    string `json:"sha"`
	Env    string `json:"env,omitempty"`
	Detail string `json:"detail,omitempty"`
	At     int64  `json:"at"`   // Unix milliseconds
	Text   string `json:"text"` // the message people get on other channels
}

// Send implements Channel.
func (w Webhook) Send(ctx context.Context, e store.Event) error {
	return post(ctx, w.URL, w.Secret, Payload{
		ID: e.ID, Event: e.Kind, Repo: e.Run.Repo, Run: e.Run.ID, Ref: e.Run.Ref, SHA: e.Run.SHA,
		Env: e.Env, Detail: e.Detail, At: e.At, Text: text(e),
	})
}

// client does not follow redirects: the message would go somewhere the
// operator did not configure.
var client = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func post(ctx context.Context, target string, secret []byte, payload any) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(data))
	if err != nil {
		return errors.New("the webhook URL is not valid") // err would show the URL
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "heroci")
	if len(secret) > 0 {
		mac := hmac.New(sha256.New, secret)
		mac.Write(data)
		req.Header.Set("X-Hero-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := client.Do(req)
	if err != nil {
		return withoutURL(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 == 2 {
		return nil
	}
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
	return fmt.Errorf("the webhook answered %s: %s", resp.Status, oneLine(string(answer)))
}

// withoutURL removes the URL from an HTTP client's error: whoever has a
// Slack or Discord webhook URL can post with it.
func withoutURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}
