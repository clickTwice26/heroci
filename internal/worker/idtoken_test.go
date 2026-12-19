package worker

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/oidc"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/store"
)

func TestIDTokenGrants(t *testing.T) {
	key, err := oidc.LoadOrCreateKey(filepath.Join(t.TempDir(), "k.pem"))
	if err != nil {
		t.Fatal(err)
	}
	iss, err := oidc.NewIssuer("https://ci.example.test", key)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	log := runner.NewLog(&out)
	run := store.Run{ID: 3, Repo: "acme/app", Ref: "v1.2", SHA: "abc", Event: pipeline.EventTag}
	job := &pipeline.Job{ID: "deploy"}

	if (Deps{}).idToken(run, log) != nil {
		t.Error("a hook without an issuer")
	}
	env, revoke := Deps{IDTokens: iss}.idToken(run, log)(job)
	request := env["ACTIONS_ID_TOKEN_REQUEST_TOKEN"]
	if env["HERO_OIDC_REQUEST_TOKEN"] != request || env["ACTIONS_ID_TOKEN_REQUEST_URL"] != iss.RequestURL() {
		t.Fatalf("env = %v", env)
	}
	if _, err := iss.Token(request, "x"); err != nil {
		t.Errorf("token: %v", err)
	}
	log.Printf("deploy", "leak %s", request)
	if strings.Contains(out.String(), request) {
		t.Error("the request token is not masked")
	}
	revoke()
	if _, err := iss.Token(request, "x"); err == nil {
		t.Error("a revoked grant still works")
	}

	shadow := Deps{IDTokens: iss, Shadow: func(string) bool { return true }}
	if env, _ := shadow.idToken(run, log)(job); len(env) != 0 || !strings.Contains(out.String(), "shadow runs get no ID tokens") {
		t.Errorf("shadow: %v\n%s", env, out.String())
	}
}
