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
	// HeadCommit is the commit pushed. For an annotated tag, After is the
	// tag object and HeadCommit.ID the commit it points to.
	HeadCommit *struct {
		ID string `json:"id"`
	} `json:"head_commit"`
	Repo struct {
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

// Tag returns the tag name, or "" if the push was not of a tag.
func (p Push) Tag() string {
	tag, _ := strings.CutPrefix(p.Ref, "refs/tags/")
	if tag == p.Ref {
		return ""
	}
	return tag
}

// Commit returns the commit to build: the one a tag points to for tags.
func (p Push) Commit() string {
	if p.HeadCommit != nil && p.HeadCommit.ID != "" {
		return p.HeadCommit.ID
	}
	return p.After
}

// Buildable reports whether the push left a commit to build: a branch or
// a tag pushed, not deleted.
func (p Push) Buildable() bool {
	return !p.Deleted && (p.Branch() != "" || p.Tag() != "") && strings.Trim(p.Commit(), "0") != ""
}
