//go:build unix

package server

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/github"
	"github.com/clickTwice26/heroci/internal/oidc"
	"github.com/clickTwice26/heroci/internal/state"
)

// TestServerSignsIDTokensForJobs pushes a commit whose job asks the
// server for an ID token, and checks the token with the server's keys.
func TestServerSignsIDTokensForJobs(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl not installed")
	}
	shared := t.TempDir() // the step learns the server's address here, and leaves the token
	step := fmt.Sprintf(`curl -fsS -H "Authorization: Bearer $HERO_OIDC_REQUEST_TOKEN" `+
		`"http://$(cat %[1]s/addr)/oidc/token?v=1&audience=sts.amazonaws.com" > %[1]s/token.json && `+
		`echo "$HERO_OIDC_REQUEST_TOKEN" > %[1]s/request && echo "$ACTIONS_ID_TOKEN_REQUEST_URL" > %[1]s/url`, shared)
	src, sha := gitRepo(t, "version: 1\non: { push: {} }\njobs:\n  deploy:\n    id_token: true\n    steps:\n      - run: '"+
		strings.ReplaceAll(step, "'", "''")+"'\n")
	dataDir := t.TempDir()
	yml := fmt.Sprintf("version: 1\nlisten: 127.0.0.1:0\ndata_dir: %s\nshutdown_grace: 5s\noidc: { issuer: https://ci.example.test }\n", dataDir) +
		strings.Replace(minimalServerConfig, "version: 1\n", "", 1)
	yml = strings.Replace(yml, "https://github.com/acme/app.git", src, 1)
	cfg, err := LoadConfig(writeConfig(t, yml, 0o600))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv, err := New(ctx, cfg, "test", quiet)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx) }()
	defer func() { cancel(); <-served }()
	base := "http://" + srv.Addr()
	if err := os.WriteFile(filepath.Join(shared, "addr"), []byte(srv.Addr()), 0o600); err != nil {
		t.Fatal(err)
	}

	var discovery map[string]any
	getJSON(t, base+oidc.DiscoveryPath, &discovery)
	if discovery["issuer"] != "https://ci.example.test" {
		t.Fatalf("discovery = %v", discovery)
	}
	var jwks struct{ Keys []oidc.JWK }
	getJSON(t, base+oidc.KeysPath, &jwks)

	body := pushBody("acme/app", "refs/heads/main", sha)
	req, _ := http.NewRequest(http.MethodPost, base+"/webhook/github", strings.NewReader(body))
	req.Header.Set("X-GitHub-Delivery", "oidc-1")
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set(github.SignatureHeader, github.Sign(cfg.Repos["acme/app"].Secret(), []byte(body)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusAccepted {
		t.Fatalf("webhook: %v %v", resp, err)
	}
	_ = resp.Body.Close()

	run := waitForRun(t, filepath.Join(dataDir, "hero.db"), 30*time.Second)
	if run.State != state.Success {
		log, _ := os.ReadFile(filepath.Join(dataDir, "logs", "1", "attempt-1.log"))
		t.Fatalf("run = %+v\n%s", run, log)
	}
	var answer struct{ Value string }
	data, _ := os.ReadFile(filepath.Join(shared, "token.json"))
	if err := json.Unmarshal(data, &answer); err != nil {
		t.Fatalf("token.json %q: %v", data, err)
	}
	claims := checkJWT(t, answer.Value, jwks.Keys)
	if claims["iss"] != "https://ci.example.test" || claims["aud"] != "sts.amazonaws.com" ||
		claims["sub"] != "repo:acme/app:ref:refs/heads/main" || claims["sha"] != sha || claims["job"] != "deploy" {
		t.Errorf("claims = %v", claims)
	}
	if url, _ := os.ReadFile(filepath.Join(shared, "url")); strings.TrimSpace(string(url)) != "https://ci.example.test/oidc/token?v=1" {
		t.Errorf("request URL = %q", url)
	}
	log, _ := os.ReadFile(filepath.Join(dataDir, "logs", "1", "attempt-1.log"))
	request, _ := os.ReadFile(filepath.Join(shared, "request"))
	if r := strings.TrimSpace(string(request)); r == "" || strings.Contains(string(log), r) {
		t.Errorf("the request token is empty or in the log")
	}

	// The job has ended: its request token no longer works.
	req, _ = http.NewRequest(http.MethodGet, base+oidc.TokenPath+"?v=1", nil)
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(request)))
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("after the job: %v %v", resp, err)
	}
	if resp != nil {
		_ = resp.Body.Close()
	}
}

func getJSON(t *testing.T, url string, v any) {
	t.Helper()
	resp, err := http.Get(url) //nolint:noctx // a test server
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}

// checkJWT checks token's RS256 signature with the key its kid names.
func checkJWT(t *testing.T, token string, keys []oidc.JWK) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token %q", token)
	}
	dec := func(s string) []byte {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var header map[string]string
	_ = json.Unmarshal(dec(parts[0]), &header)
	for _, k := range keys {
		if k.Kid != header["kid"] {
			continue
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(dec(k.N)), E: int(new(big.Int).SetBytes(dec(k.E)).Int64())}
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], dec(parts[2])); err != nil {
			t.Fatalf("signature: %v", err)
		}
		var claims map[string]any
		_ = json.Unmarshal(dec(parts[1]), &claims)
		return claims
	}
	t.Fatalf("no key %q", header["kid"])
	return nil
}
