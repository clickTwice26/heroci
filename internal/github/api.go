package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// DefaultAPIURL is github.com's REST API. GitHub Enterprise Server uses
// https://<host>/api/v3.
const DefaultAPIURL = "https://api.github.com"

// requestTimeout bounds every call: a hung GitHub never hangs heroci.
const requestTimeout = 30 * time.Second

// API is a small client for the few GitHub REST calls heroci makes.
type API struct {
	BaseURL string // default DefaultAPIURL
	HTTP    *http.Client
	Tokens  Tokens // nil only for App sign-in itself
}

// Error is a failed GitHub API call.
type Error struct {
	Status  int    // HTTP status; 0 if no response arrived
	Message string // GitHub's message, or the network error
}

func (e *Error) Error() string {
	if e.Status == 0 {
		return "GitHub API: " + e.Message
	}
	return fmt.Sprintf("GitHub API: %d %s", e.Status, e.Message)
}

// Temporary reports whether retrying later may succeed: network errors,
// rate limits and GitHub's own failures. Other 4xx answers will not change.
func Temporary(err error) bool {
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		return true // not even an answer: likely the network or a timeout
	}
	s := apiErr.Status
	return s == 0 || s == http.StatusTooManyRequests || s >= 500 ||
		(s == http.StatusForbidden && strings.Contains(strings.ToLower(apiErr.Message), "rate limit"))
}

// call makes an authenticated call for repo.
func (api *API) call(ctx context.Context, repo, method, path string, in, out any) error {
	token, err := api.Tokens.Token(ctx, repo)
	if err != nil {
		return err
	}
	return api.do(ctx, token, method, path, in, out)
}

func (api *API) do(ctx context.Context, token, method, path string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	base := api.BaseURL
	if base == "" {
		base = DefaultAPIURL
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(base, "/")+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "heroci")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := api.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return &Error{Message: err.Error()}
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return &Error{Status: resp.StatusCode, Message: err.Error()}
	}
	if resp.StatusCode >= 300 {
		var msg struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &msg)
		return &Error{Status: resp.StatusCode, Message: firstNonEmpty(msg.Message, http.StatusText(resp.StatusCode))}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return errcode.Wrap(errcode.GitHubAPI, err, "%s %s: unexpected answer", method, path)
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
