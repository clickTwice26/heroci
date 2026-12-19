package oidc

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIssuer(t *testing.T) {
	if _, err := NewIssuer("http://ci.example.com", nil); err == nil {
		t.Error("an http issuer was accepted")
	}
	if _, err := NewIssuer("https://ci.example.com/hero", nil); err == nil {
		t.Error("an issuer with a path was accepted")
	}
	key, err := LoadOrCreateKey(filepath.Join(t.TempDir(), "k.pem"))
	if err != nil {
		t.Fatal(err)
	}
	iss, err := NewIssuer("https://ci.example.com/", key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	iss.Now = func() time.Time { return now }
	srv := httptest.NewServer(iss.Handler())
	defer srv.Close()

	get := func(path, bearer string) (int, map[string]any) {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body)
		return resp.StatusCode, body
	}

	_, disc := get(DiscoveryPath, "")
	if disc["issuer"] != "https://ci.example.com" || disc["jwks_uri"] != "https://ci.example.com/.well-known/jwks" {
		t.Errorf("discovery = %v", disc)
	}
	_, keys := get(KeysPath, "")
	var jwks struct{ Keys []JWK }
	data, _ := json.Marshal(keys)
	_ = json.Unmarshal(data, &jwks)
	if len(jwks.Keys) != 1 || jwks.Keys[0].Kid != key.ID {
		t.Fatalf("jwks = %v", keys)
	}

	request, revoke := iss.Grant(Job{Repo: "acme/app", Ref: "main", SHA: "abc", Event: "push", RunID: 42, JobID: "deploy"}, time.Hour)
	if !strings.HasSuffix(iss.RequestURL(), TokenPath+"?v=1") {
		t.Errorf("request URL = %s", iss.RequestURL())
	}
	status, body := get(TokenPath+"?v=1&audience=sts.amazonaws.com", request)
	if status != http.StatusOK {
		t.Fatalf("token: %d %v", status, body)
	}
	claims := verify(t, body["value"].(string), jwks.Keys[0])
	want := map[string]any{
		"iss": "https://ci.example.com", "aud": "sts.amazonaws.com", "sub": "repo:acme/app:ref:refs/heads/main",
		"repository": "acme/app", "repository_owner": "acme", "ref": "refs/heads/main", "sha": "abc", "event_name": "push",
		"run_id": "42", "job": "deploy", "exp": float64(now.Add(Lifetime).Unix()), "iat": float64(now.Unix()),
	}
	for k, v := range want {
		if claims[k] != v {
			t.Errorf("claim %s = %v, want %v", k, claims[k], v)
		}
	}
	if _, body := get(TokenPath+"?v=1", request); verify(t, body["value"].(string), jwks.Keys[0])["aud"] != "https://ci.example.com" {
		t.Error("the default audience is not the issuer")
	}

	for name, bearer := range map[string]string{"none": "", "wrong": "nope"} {
		if status, _ := get(TokenPath+"?v=1", bearer); status != http.StatusUnauthorized {
			t.Errorf("%s: status %d", name, status)
		}
	}
	if status, _ := get(TokenPath+"?v=1&audience=a%0Ab", request); status != http.StatusBadRequest {
		t.Errorf("bad audience: status %d", status)
	}
	revoke()
	if status, _ := get(TokenPath+"?v=1", request); status != http.StatusUnauthorized {
		t.Errorf("after revoke: status %d", status)
	}
	expiring, _ := iss.Grant(Job{Repo: "acme/app"}, time.Minute)
	now = now.Add(2 * time.Minute)
	if status, _ := get(TokenPath+"?v=1", expiring); status != http.StatusUnauthorized {
		t.Errorf("after the grant expired: status %d", status)
	}
}

func TestClaims(t *testing.T) {
	for job, sub := range map[Job]string{
		{Repo: "a/b", Ref: "v1.0", Tag: true}:                "repo:a/b:ref:refs/tags/v1.0",
		{Repo: "a/b", Ref: "feature", Event: "pull_request"}: "repo:a/b:pull_request",
	} {
		if got := job.Claims()["sub"]; got != sub {
			t.Errorf("%+v: sub = %v", job, got)
		}
	}
}
