package server

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/github"
)

// githubConfig is minimalServerConfig with a github section; KEY and
// TOKEN become paths to a private key and a token file.
func githubConfig(t *testing.T, base, section string) string {
	t.Helper()
	dir := t.TempDir()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyPath, tokenPath := filepath.Join(dir, "app.pem"), filepath.Join(dir, "token")
	pemData := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(keyPath, pemData, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, []byte("github_pat_x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	section = strings.NewReplacer("KEY", keyPath, "TOKEN", tokenPath).Replace(section)
	return writeConfig(t, base+section, 0o600)
}

func TestGitHubConfig(t *testing.T) {
	c, err := LoadConfig(githubConfig(t, minimalServerConfig, "github:\n  app_id: 42\n  private_key_file: KEY\n"))
	if err != nil {
		t.Fatal(err)
	}
	api := c.API()
	if api == nil || api.BaseURL != github.DefaultAPIURL {
		t.Fatalf("api = %+v", api)
	}
	if app, ok := api.Tokens.(*github.App); !ok || app.ID != 42 {
		t.Errorf("tokens = %T", api.Tokens)
	}
	if !c.Reports("acme/app") || c.Reports("acme/other") {
		t.Error("Reports wrong")
	}

	c, err = LoadConfig(githubConfig(t, minimalServerConfig, "github:\n  token_file: TOKEN\n"))
	if err != nil {
		t.Fatal(err)
	}
	if tok, ok := c.API().Tokens.(github.StaticToken); !ok || tok != "github_pat_x" {
		t.Errorf("token = %v", c.API().Tokens)
	}

	c, _ = LoadConfig(writeConfig(t, minimalServerConfig, 0o600))
	if c.API() != nil || c.Reports("acme/app") {
		t.Error("reporting on without a github section")
	}
}

func TestGitHubConfigErrors(t *testing.T) {
	tests := map[string]string{
		"both":        "github:\n  app_id: 1\n  private_key_file: KEY\n  token_file: TOKEN\n",
		"neither":     "github: {api_url: https://ghe.example.com/api/v3}\n",
		"http api":    "github:\n  api_url: http://ghe.example.com\n  token_file: TOKEN\n",
		"missing key": "github:\n  app_id: 1\n  private_key_file: /nope\n",
		"key not pem": "github:\n  app_id: 1\n  private_key_file: TOKEN\n",
	}
	for name, section := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadConfig(githubConfig(t, minimalServerConfig, section)); err == nil || !strings.Contains(err.Error(), "github:") {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestRepoReportOff(t *testing.T) {
	yml := strings.Replace(minimalServerConfig, "webhook_secret_file: SECRET", "webhook_secret_file: SECRET\n    report: false", 1)
	c, err := LoadConfig(githubConfig(t, yml, "github:\n  token_file: TOKEN\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Reports("acme/app") {
		t.Error("report: false ignored")
	}
}

func TestShadowRepoNeverReports(t *testing.T) {
	yml := strings.Replace(minimalServerConfig, "webhook_secret_file: SECRET", "webhook_secret_file: SECRET\n    shadow: true", 1)
	c, err := LoadConfig(githubConfig(t, yml, "github:\n  token_file: TOKEN\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Reports("acme/app") || !c.Shadow("acme/app") || c.Shadow("acme/other") {
		t.Error("shadow: true not applied")
	}
}

func TestSecureURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://api.github.com":         true,
		"https://ghe.example.com/api/v3": true,
		"http://127.0.0.1:9000":          true,
		"http://localhost:9000":          true,
		"http://ghe.example.com":         false,
		"http://127.0.0.1.evil.com":      false,
		"ftp://localhost":                false,
		"not a url":                      false,
	} {
		if got := secureURL(raw); got != want {
			t.Errorf("secureURL(%q) = %v", raw, got)
		}
	}
}
