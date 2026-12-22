package server

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/notify"
)

// writeSecret writes a private file and returns its path.
func writeSecret(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(content+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestNotifyChannels(t *testing.T) {
	url := writeSecret(t, "https://hooks.example.com/x")
	secret := writeSecret(t, "0123456789abcdef")
	c := &Config{Repos: map[string]*Repo{"acme/app": {}}, Notify: map[string]*Notify{
		"a-slack": {Type: "slack", URLFile: url, Repos: []string{"acme/app"}, Events: []string{"run_failed"}},
		"b-hook":  {Type: "webhook", URLFile: url, SecretFile: secret},
		"c-mail":  {Type: "email", SMTP: "smtp.example.com:587", Username: "u", PasswordFile: secret, From: "ci@example.com", To: []string{"a@example.com"}},
	}}
	if problems := c.validateNotify(); len(problems) > 0 {
		t.Fatal(problems)
	}
	want := []notify.Target{
		{Name: "a-slack", Channel: notify.Slack{URL: "https://hooks.example.com/x"}, Events: []string{"run_failed"}, Repos: []string{"acme/app"}},
		{Name: "b-hook", Channel: notify.Webhook{URL: "https://hooks.example.com/x", Secret: []byte("0123456789abcdef")}},
		{Name: "c-mail", Channel: notify.Email{Server: "smtp.example.com:587", Username: "u", Password: "0123456789abcdef", From: "ci@example.com", To: []string{"a@example.com"}}},
	}
	if got := c.notifyTargets(); !reflect.DeepEqual(got, want) {
		t.Errorf("targets = %+v", got)
	}
	if files := c.KeyFiles(); len(files) != 2 {
		t.Errorf("KeyFiles = %v, want the URL and the secret", files)
	}
}

func TestNotifyProblems(t *testing.T) {
	url := writeSecret(t, "https://hooks.example.com/x")
	open := writeSecret(t, "https://hooks.example.com/x")
	if err := os.Chmod(open, 0o644); err != nil {
		t.Fatal(err)
	}
	mail := func(change func(*Notify)) *Notify {
		n := &Notify{Type: "email", SMTP: "smtp.example.com:587", From: "ci@example.com", To: []string{"a@example.com"}}
		change(n)
		return n
	}
	for want, n := range map[string]*Notify{
		"type is required":         nil,
		"type must be":             {Type: "pager"},
		"url_file is required":     {Type: "slack"},
		"chmod 600":                {Type: "slack", URLFile: open},
		"https://":                 {Type: "slack", URLFile: writeSecret(t, "http://hooks.example.com/x")},
		"unknown event":            {Type: "slack", URLFile: url, Events: []string{"run_exploded"}},
		"not in repos":             {Type: "slack", URLFile: url, Repos: []string{"acme/other"}},
		"only for type: webhook":   {Type: "slack", URLFile: url, SecretFile: url},
		"only for type: email":     {Type: "slack", URLFile: url, From: "ci@example.com"},
		"shorter than 16":          {Type: "webhook", URLFile: url, SecretFile: writeSecret(t, "short")},
		"not for type: email":      mail(func(n *Notify) { n.URLFile = url }),
		"host:port":                mail(func(n *Notify) { n.SMTP = "smtp.example.com" }),
		"from and to are required": mail(func(n *Notify) { n.To = nil }),
		"not an email address":     mail(func(n *Notify) { n.To = []string{"a@example.com\r\nBcc: b@example.com"} }),
		"go together":              mail(func(n *Notify) { n.Username = "u" }),
	} {
		c := &Config{Notify: map[string]*Notify{"team": n}}
		if got := strings.Join(c.validateNotify(), "\n"); !strings.Contains(got, want) {
			t.Errorf("want a problem with %q, got %q", want, got)
		}
	}
}
