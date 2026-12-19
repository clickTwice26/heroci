package github

import (
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
)

func TestVerifySignature(t *testing.T) {
	secret := []byte("s3cret")
	body := []byte(`{"zen":"Keep it simple."}`)
	good := Sign(secret, body)

	tests := []struct {
		name   string
		secret []byte
		body   []byte
		header string
		ok     bool
	}{
		{"valid", secret, body, good, true},
		{"wrong secret", []byte("other"), body, good, false},
		{"tampered body", secret, []byte(`{"zen":"x"}`), good, false},
		{"missing header", secret, body, "", false},
		{"sha1 header", secret, body, "sha1=abc", false},
		{"not hex", secret, body, "sha256=zz", false},
		{"no secret configured", nil, body, good, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := VerifySignature(tt.secret, tt.body, tt.header)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v, want ok=%v", err, tt.ok)
			}
			if err != nil {
				if code, _ := errcode.Of(err); code != errcode.WebhookSignature {
					t.Errorf("code = %s", code)
				}
			}
		})
	}
}

func TestParsePush(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main","after":"0a1b2c","deleted":false,
		"repository":{"full_name":"acme/app","clone_url":"https://github.com/acme/app.git"}}`)
	p, err := ParsePush(body)
	if err != nil {
		t.Fatal(err)
	}
	if p.Branch() != "main" || p.Repo.FullName != "acme/app" || !p.Buildable() {
		t.Errorf("push = %+v", p)
	}

	for name, body := range map[string]string{
		"not json":      `{`,
		"no repository": `{"ref":"refs/heads/main"}`,
	} {
		if _, err := ParsePush([]byte(body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestTagPush(t *testing.T) {
	p, err := ParsePush([]byte(`{"ref": "refs/tags/v1.0", "after": "tagobject", "head_commit": {"id": "commit"},
		"repository": {"full_name": "acme/app"}}`))
	if err != nil || p.Tag() != "v1.0" || p.Branch() != "" || p.Commit() != "commit" {
		t.Errorf("tag push = %+v, %v", p, err)
	}
	if p := (Push{Ref: "refs/heads/main", After: "abc"}); p.Tag() != "" || p.Commit() != "abc" {
		t.Errorf("branch push: tag %q, commit %q", p.Tag(), p.Commit())
	}
}

func TestBuildable(t *testing.T) {
	tests := []struct {
		name string
		push Push
		want bool
	}{
		{"branch", Push{Ref: "refs/heads/dev", After: "abc"}, true},
		{"deleted", Push{Ref: "refs/heads/dev", After: "000", Deleted: true}, false},
		{"zero sha", Push{Ref: "refs/heads/dev", After: "0000000000"}, false},
		{"tag", Push{Ref: "refs/tags/v1", After: "abc"}, true},
		{"deleted tag", Push{Ref: "refs/tags/v1", After: "0000", Deleted: true}, false},
		{"other ref", Push{Ref: "refs/notes/x", After: "abc"}, false},
	}
	for _, tt := range tests {
		if got := tt.push.Buildable(); got != tt.want {
			t.Errorf("%s: Buildable = %v", tt.name, got)
		}
	}
}

func FuzzParsePush(f *testing.F) {
	f.Add([]byte(`{"ref":"refs/heads/main","repository":{"full_name":"a/b"}}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		p, err := ParsePush(body)
		if err == nil {
			_ = p.Buildable() // must never panic
		}
	})
}
