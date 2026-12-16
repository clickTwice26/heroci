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
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeGitHub answers the App sign-in calls and checks the JWT's signature.
func fakeGitHub(t *testing.T, key *rsa.PrivateKey, issued *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jwt := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if err := verifyJWT(jwt, &key.PublicKey); err != nil {
			http.Error(w, `{"message":"bad JWT"}`, http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/repos/acme/app/installation":
			_, _ = w.Write([]byte(`{"id": 77}`))
		case "/app/installations/77/access_tokens":
			n := issued.Add(1)
			exp := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
			_, _ = w.Write([]byte(`{"token":"tok-` + strconv.Itoa(int(n)) + `","expires_at":"` + exp + `"}`))
		default:
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		}
	}))
}

func verifyJWT(jwt string, pub *rsa.PublicKey) error {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return errors.New("not a JWT")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		return err
	}
	claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var c struct{ Iss string }
	if err := json.Unmarshal(claims, &c); err != nil || c.Iss != "12" {
		return errors.New("wrong issuer")
	}
	return nil
}

func testKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestAppToken(t *testing.T) {
	key := testKey(t)
	var issued atomic.Int32
	srv := fakeGitHub(t, key, &issued)
	defer srv.Close()

	clock := time.Now()
	app := &App{ID: 12, Key: key, API: &API{BaseURL: srv.URL}, now: func() time.Time { return clock }}
	ctx := context.Background()
	first, err := app.Token(ctx, "acme/app")
	if err != nil || first != "tok-1" {
		t.Fatalf("token = %q, %v", first, err)
	}
	if again, _ := app.Token(ctx, "acme/app"); again != "tok-1" || issued.Load() != 1 {
		t.Errorf("cached token = %q after %d issues", again, issued.Load())
	}
	clock = clock.Add(56 * time.Minute) // inside the renewal margin
	if renewed, _ := app.Token(ctx, "acme/app"); renewed != "tok-2" {
		t.Errorf("renewed token = %q", renewed)
	}
	if _, err := app.Token(ctx, "acme/other"); err == nil || !strings.Contains(err.Error(), "installed") {
		t.Errorf("not installed: %v", err)
	}
}

func TestParsePrivateKey(t *testing.T) {
	key := testKey(t)
	pkcs1 := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	pkcs8 := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	for name, data := range map[string][]byte{"pkcs1": pkcs1, "pkcs8": pkcs8} {
		if got, err := ParsePrivateKey(data); err != nil || !got.Equal(key) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ParsePrivateKey([]byte("nope")); err == nil {
		t.Error("garbage accepted")
	}
}

func TestTemporary(t *testing.T) {
	tests := []struct {
		err  error
		want bool
	}{
		{&Error{Message: "connection refused"}, true},
		{&Error{Status: 502}, true},
		{&Error{Status: 429}, true},
		{&Error{Status: 403, Message: "API rate limit exceeded"}, true},
		{&Error{Status: 403, Message: "Resource not accessible by integration"}, false},
		{&Error{Status: 422, Message: "Validation Failed"}, false},
		{errors.New("timeout"), true},
	}
	for _, tt := range tests {
		if got := Temporary(tt.err); got != tt.want {
			t.Errorf("Temporary(%v) = %v", tt.err, got)
		}
	}
}
