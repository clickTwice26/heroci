package github

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// SignatureHeader is the HTTP header GitHub signs deliveries with.
const SignatureHeader = "X-Hub-Signature-256"

// VerifySignature checks header ("sha256=<hex>") against the HMAC-SHA256 of
// body with secret. An empty secret never verifies.
func VerifySignature(secret, body []byte, header string) error {
	if len(secret) == 0 {
		return errcode.New(errcode.WebhookSignature, "no webhook secret is configured")
	}
	hexSum, ok := strings.CutPrefix(header, "sha256=")
	if !ok {
		return errcode.New(errcode.WebhookSignature, "missing %s header", SignatureHeader)
	}
	got, err := hex.DecodeString(hexSum)
	if err != nil {
		return errcode.New(errcode.WebhookSignature, "malformed signature")
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return errcode.New(errcode.WebhookSignature, "signature does not match")
	}
	return nil
}

// Sign returns the header value GitHub would send for body. Used by tests
// and by `hero` when it sends test deliveries.
func Sign(secret, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// Push is the part of a push event heroci needs.
type Push struct {
	Ref     string `json:"ref"`     // "refs/heads/main" or "refs/tags/v1.0"
	Before  string `json:"before"`  // commit SHA before the push; all zeros for a new branch
	After   string `json:"after"`   // commit SHA after the push
	Deleted bool   `json:"deleted"` // the branch or tag was deleted
	Repo    struct {
		FullName string `json:"full_name"` // "owner/name"
		CloneURL string `json:"clone_url"`
	} `json:"repository"`
}

// ParsePush reads a push event body.
func ParsePush(body []byte) (Push, error) {
	var p Push
	if err := json.Unmarshal(body, &p); err != nil {
		return p, errcode.Wrap(errcode.WebhookPayload, err, "invalid push event")
	}
	if p.Ref == "" || p.Repo.FullName == "" {
		return p, errcode.New(errcode.WebhookPayload, "push event without ref or repository")
	}
	return p, nil
}

// Branch returns the branch name, or "" if the push was not to a branch.
func (p Push) Branch() string {
	branch, _ := strings.CutPrefix(p.Ref, "refs/heads/")
	if branch == p.Ref {
		return ""
	}
	return branch
}

// Buildable reports whether the push left a commit to build: not a
// deletion and not to a tag (tags are handled in a later milestone).
func (p Push) Buildable() bool {
	return !p.Deleted && p.Branch() != "" && strings.Trim(p.After, "0") != ""
}
