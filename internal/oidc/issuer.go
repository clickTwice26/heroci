package oidc

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Paths the issuer serves, under its URL.
const (
	DiscoveryPath = "/.well-known/openid-configuration"
	KeysPath      = "/.well-known/jwks"
	TokenPath     = "/oidc/token"
)

// Lifetime is how long an ID token is valid: long enough to log in to a
// cloud, short enough that a leaked token is soon useless.
const Lifetime = 10 * time.Minute

var errBadToken = errors.New("invalid token")

// Issuer signs ID tokens for the jobs it granted them to.
type Issuer struct {
	URL string // https://ci.example.com: the iss claim
	Key *Key
	Now func() time.Time

	mu     sync.Mutex
	grants map[string]*grant // by SHA-256 of the request token
}

type grant struct {
	claims  map[string]any
	expires time.Time
}

// NewIssuer returns an issuer at url, which must be an https URL without
// a path: clouds fetch url + DiscoveryPath.
func NewIssuer(rawURL string, key *Key) (*Issuer, error) {
	if err := CheckURL(rawURL); err != nil {
		return nil, err
	}
	return &Issuer{URL: strings.TrimSuffix(rawURL, "/"), Key: key, Now: time.Now, grants: map[string]*grant{}}, nil
}

// CheckURL checks an issuer URL.
func CheckURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.User != nil {
		return fmt.Errorf("the issuer must be an https URL with no path, such as https://ci.example.com (got %q)", rawURL)
	}
	return nil
}

// Job is what the tokens of one job say about it.
type Job struct {
	Repo    string // owner/name
	Ref     string // branch or tag name; "" for none
	Tag     bool
	SHA     string
	Event   string // GitHub's event names: push, pull_request, workflow_dispatch, ...
	RunID   int64
	Attempt int
	JobID   string
}

// Claims are the claims of a job's tokens, without the times and the
// audience. The subject is GitHub's: repo:<repo>:pull_request for a pull
// request, else repo:<repo>:ref:<full ref>.
func (j Job) Claims() map[string]any {
	ref, kind := "refs/heads/"+j.Ref, "branch"
	if j.Tag {
		ref, kind = "refs/tags/"+j.Ref, "tag"
	}
	if j.Ref == "" {
		ref, kind = "", ""
	}
	sub := "repo:" + j.Repo + ":ref:" + ref
	if j.Event == "pull_request" {
		sub = "repo:" + j.Repo + ":pull_request"
	}
	owner, _, _ := strings.Cut(j.Repo, "/")
	return map[string]any{
		"sub": sub, "repository": j.Repo, "repository_owner": owner,
		"ref": ref, "ref_type": kind, "sha": j.SHA, "event_name": j.Event,
		"run_id": fmt.Sprint(j.RunID), "run_attempt": fmt.Sprint(max(j.Attempt, 1)), "job": j.JobID,
		"actor": "hero", "runner_environment": "self-hosted",
	}
}

// Grant lets the bearer of the returned request token get ID tokens for
// job until revoke is called, or until ttl has passed if it never is.
func (i *Issuer) Grant(job Job, ttl time.Duration) (requestToken string, revoke func()) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	requestToken = hex.EncodeToString(b)
	id := hashToken(requestToken)
	i.mu.Lock()
	defer i.mu.Unlock()
	i.dropExpired()
	i.grants[id] = &grant{claims: job.Claims(), expires: i.Now().Add(ttl)}
	return requestToken, func() {
		i.mu.Lock()
		defer i.mu.Unlock()
		delete(i.grants, id)
	}
}

func (i *Issuer) dropExpired() {
	now := i.Now()
	for id, g := range i.grants {
		if now.After(g.expires) {
			delete(i.grants, id)
		}
	}
}

func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// RequestURL is ACTIONS_ID_TOKEN_REQUEST_URL. It has a query already, as
// GitHub's does: actions append &audience=....
func (i *Issuer) RequestURL() string { return i.URL + TokenPath + "?v=1" }

// Token signs an ID token for the grant of requestToken, for audience
// (the issuer's URL when empty).
func (i *Issuer) Token(requestToken, audience string) (string, error) {
	if audience == "" {
		audience = i.URL
	}
	if len(audience) > 512 || strings.ContainsFunc(audience, unicode.IsControl) {
		return "", errors.New("invalid audience")
	}
	i.mu.Lock()
	g, ok := i.grants[hashToken(requestToken)]
	now := i.Now()
	i.mu.Unlock()
	if !ok || now.After(g.expires) {
		return "", errBadToken
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	claims := maps.Clone(g.claims)
	maps.Copy(claims, map[string]any{
		"iss": i.URL, "aud": audience, "jti": hex.EncodeToString(b),
		"iat": now.Unix(), "nbf": now.Add(-5 * time.Second).Unix(), "exp": now.Add(Lifetime).Unix(),
	})
	return i.Key.Sign(claims)
}

// Handler serves the discovery document, the public keys and tokens.
func (i *Issuer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+DiscoveryPath, i.serveDiscovery)
	mux.HandleFunc("GET "+KeysPath, i.serveKeys)
	mux.HandleFunc("GET "+TokenPath, i.serveToken)
	return mux
}

func (i *Issuer) serveDiscovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                i.URL,
		"jwks_uri":                              i.URL + KeysPath,
		"response_types_supported":              []string{"id_token"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"scopes_supported":                      []string{"openid"},
		"claims_supported": []string{"sub", "aud", "exp", "iat", "iss", "jti", "nbf", "repository", "repository_owner",
			"ref", "ref_type", "sha", "event_name", "run_id", "run_attempt", "job", "actor", "runner_environment"},
	})
}

func (i *Issuer) serveKeys(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"keys": []JWK{i.Key.JWK()}})
}

// serveToken answers GitHub's request: GET with "Authorization: Bearer
// <request token>" and ?audience=, giving {"value": "<JWT>"}.
func (i *Issuer) serveToken(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	scheme, requestToken, ok := strings.Cut(auth, " ")
	if !ok || !strings.EqualFold(scheme, "bearer") || requestToken == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "a job's request token is required"})
		return
	}
	token, err := i.Token(requestToken, r.URL.Query().Get("audience"))
	switch {
	case errors.Is(err, errBadToken):
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "the request token is not valid, or its job has ended"})
	case err != nil:
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"count": len(token), "value": token})
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
