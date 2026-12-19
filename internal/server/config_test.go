package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// writeConfig writes server.yml and a secret file into a temp dir.
// SECRET in yml is replaced with the secret file's path.
func writeConfig(t *testing.T, yml string, secretMode os.FileMode) string {
	t.Helper()
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	if err := os.WriteFile(secret, []byte("0123456789abcdef-secret\n"), secretMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(secret, secretMode); err != nil { // WriteFile honours umask
		t.Fatal(err)
	}
	path := filepath.Join(dir, "server.yml")
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(yml, "SECRET", secret)), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const minimalServerConfig = `version: 1
repos:
  acme/app:
    clone_url: https://github.com/acme/app.git
    webhook_secret_file: SECRET
`

func TestLoadConfigDefaultsAndSecret(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, minimalServerConfig, 0o600))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:8080" || c.Workers != 2 || c.MaxAttempts != 2 || c.DataDir != "/var/lib/hero" {
		t.Errorf("defaults not applied: %+v", c)
	}
	if got := string(c.Repos["acme/app"].Secret()); got != "0123456789abcdef-secret" {
		t.Errorf("secret = %q (should be trimmed)", got)
	}
	if url, ok := c.CloneURL("acme/app"); !ok || url != "https://github.com/acme/app.git" {
		t.Errorf("CloneURL = %q, %v", url, ok)
	}
	if _, ok := c.CloneURL("acme/other"); ok {
		t.Error("unknown repository must not have a clone URL")
	}
}

func TestLoadConfigErrors(t *testing.T) {
	tests := []struct {
		name string
		yml  string
		mode os.FileMode
		want string
	}{
		{"secret readable by others", minimalServerConfig, 0o644, "chmod 600"},
		{"wrong version", strings.Replace(minimalServerConfig, "version: 1", "version: 2", 1), 0o600, "must be 1"},
		{"unknown key", minimalServerConfig + "colour: blue\n", 0o600, "colour"},
		{"bad repo name", strings.Replace(minimalServerConfig, "acme/app", "acme", 1), 0o600, `"owner/name"`},
		{"missing clone url", strings.Replace(minimalServerConfig, "clone_url: https://github.com/acme/app.git", "clone_url: ''", 1), 0o600, "clone_url is required"},
		{"no repos", "version: 1\n", 0o600, "at least one repository"},
		{"oidc over http", minimalServerConfig + "oidc: { issuer: http://ci.example.com }\n", 0o600, "oidc.issuer: the issuer must be an https URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadConfig(writeConfig(t, tt.yml, tt.mode))
			if code, _ := errcode.Of(err); code != errcode.ServerConfig {
				t.Fatalf("code = %q, want %s (err: %v)", code, errcode.ServerConfig, err)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}

func TestKeyFiles(t *testing.T) {
	c, err := ParseLoose([]byte(`version: 1
secrets_key_file: /etc/hero/secrets.key
github: { app_id: 1, private_key_file: /etc/hero/gh.pem }
repos:
  a/b: { clone_url: x, webhook_secret_file: /etc/hero/b.secret }
  a/c: { clone_url: x, webhook_secret_file: /etc/hero/b.secret }
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/etc/hero/b.secret", "/etc/hero/gh.pem", "/etc/hero/secrets.key"}
	if got := c.KeyFiles(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("KeyFiles = %v", got)
	}
}

func TestKeyFilesIncludeAgentsCA(t *testing.T) {
	c := &Config{DataDir: "/var/lib/hero", Agents: &Agents{Listen: ":7443", Hosts: []string{"x"}}}
	got := strings.Join(c.KeyFiles(), ",")
	if !strings.Contains(got, "/var/lib/hero/agents/ca-key.pem") || !strings.Contains(got, "/var/lib/hero/agents/ca.pem") {
		t.Errorf("KeyFiles = %s", got)
	}
}
