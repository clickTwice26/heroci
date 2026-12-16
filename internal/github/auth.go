package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Tokens gives the access token to use for a repository.
type Tokens interface {
	Token(ctx context.Context, repo string) (string, error)
}

// StaticToken is a personal access token: the simple alternative to a
// GitHub App. A fine-grained token with checks:write is enough.
type StaticToken string

// Token returns the token for every repository.
func (t StaticToken) Token(context.Context, string) (string, error) { return string(t), nil }

// App signs in as a GitHub App. Installation tokens live one hour; App
// caches each until shortly before it expires.
type App struct {
	ID  int64
	Key *rsa.PrivateKey
	API *API // only its base URL and HTTP client are used

	mu     sync.Mutex
	tokens map[string]cachedToken // by repository
	now    func() time.Time       // tests replace it
}

type cachedToken struct {
	token   string
	expires time.Time
}

// tokenMargin is how long before expiry a token is renewed, so a request
// never starts with a token about to die.
const tokenMargin = 5 * time.Minute

// ParsePrivateKey reads the PEM private key GitHub generates for an App.
func ParsePrivateKey(data []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errcode.New(errcode.GitHubAuth, "the private key file is not PEM")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errcode.Wrap(errcode.GitHubAuth, err, "read the private key")
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errcode.New(errcode.GitHubAuth, "the private key is not an RSA key")
	}
	return key, nil
}

// Token returns an installation token for repo.
func (a *App) Token(ctx context.Context, repo string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.tokens == nil {
		a.tokens = map[string]cachedToken{}
	}
	if t, ok := a.tokens[repo]; ok && a.clock().Add(tokenMargin).Before(t.expires) {
		return t.token, nil
	}
	t, err := a.newToken(ctx, repo)
	if err != nil {
		return "", errcode.Wrap(errcode.GitHubAuth, err, "GitHub App token for %s", repo)
	}
	a.tokens[repo] = t
	return t.token, nil
}

func (a *App) newToken(ctx context.Context, repo string) (cachedToken, error) {
	jwt, err := a.jwt()
	if err != nil {
		return cachedToken{}, err
	}
	var install struct {
		ID int64 `json:"id"`
	}
	if err := a.API.do(ctx, jwt, http.MethodGet, "/repos/"+repo+"/installation", nil, &install); err != nil {
		return cachedToken{}, fmt.Errorf("is the App installed on %s? %w", repo, err)
	}
	var token struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	path := "/app/installations/" + strconv.FormatInt(install.ID, 10) + "/access_tokens"
	if err := a.API.do(ctx, jwt, http.MethodPost, path, nil, &token); err != nil {
		return cachedToken{}, err
	}
	return cachedToken{token: token.Token, expires: token.ExpiresAt}, nil
}

// jwt returns the short-lived token that proves heroci holds the App's key.
// It is backdated a minute to allow for clock drift, as GitHub advises.
func (a *App) jwt() (string, error) {
	now := a.clock()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, err := json.Marshal(map[string]any{
		"iat": now.Add(-time.Minute).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(), // GitHub allows at most 10
		"iss": strconv.FormatInt(a.ID, 10),
	})
	if err != nil {
		return "", err
	}
	signed := header + "." + base64.RawURLEncoding.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signed))
	sig, err := rsa.SignPKCS1v15(rand.Reader, a.Key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (a *App) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}
