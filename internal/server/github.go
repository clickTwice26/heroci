package server

import (
	"fmt"
	"net/url"

	"github.com/clickTwice26/heroci/internal/github"
)

// GitHub is the github section of server.yml: how heroci signs in to show
// runs as check runs. Use a GitHub App (app_id and private_key_file) or a
// token (token_file), not both.
type GitHub struct {
	APIURL         string `yaml:"api_url"` // default https://api.github.com
	AppID          int64  `yaml:"app_id"`
	PrivateKeyFile string `yaml:"private_key_file"`
	TokenFile      string `yaml:"token_file"`

	tokens github.Tokens // built by validate
}

func (g *GitHub) validate() []string {
	const prefix = "github: "
	if g.APIURL == "" {
		g.APIURL = github.DefaultAPIURL
	}
	if !secureURL(g.APIURL) {
		return []string{prefix + "api_url must be an https:// URL (http:// only on this machine)"}
	}
	app := g.AppID != 0 || g.PrivateKeyFile != ""
	switch {
	case app && g.TokenFile != "":
		return []string{prefix + "use either a GitHub App (app_id, private_key_file) or token_file, not both"}
	case g.TokenFile != "":
		token, err := readPrivateFile("token_file", g.TokenFile)
		if err != nil {
			return []string{prefix + err.Error()}
		}
		g.tokens = github.StaticToken(token)
	case g.AppID <= 0 || g.PrivateKeyFile == "":
		return []string{prefix + "set app_id and private_key_file (a GitHub App), or token_file"}
	default:
		pem, err := readPrivateFile("private_key_file", g.PrivateKeyFile)
		if err != nil {
			return []string{prefix + err.Error()}
		}
		key, err := github.ParsePrivateKey(pem)
		if err != nil {
			return []string{fmt.Sprintf("%sprivate_key_file %s: %v", prefix, g.PrivateKeyFile, err)}
		}
		g.tokens = &github.App{ID: g.AppID, Key: key, API: &github.API{BaseURL: g.APIURL}}
	}
	return nil
}

// API returns the GitHub client, or nil when server.yml has no github section.
func (c *Config) API() *github.API {
	if c.GitHub == nil {
		return nil
	}
	return &github.API{BaseURL: c.GitHub.APIURL, Tokens: c.GitHub.tokens}
}

// Reports tells whether a repository's runs are shown on GitHub. Shadow
// repositories never are: their checks would sit next to the real ones.
func (c *Config) Reports(repo string) bool {
	r := c.Repos[repo]
	return c.GitHub != nil && r != nil && !r.Shadow && (r.Report == nil || *r.Report)
}

// Shadow tells whether a repository runs in shadow mode: no deploys, no
// reports to GitHub.
func (c *Config) Shadow(repo string) bool {
	r := c.Repos[repo]
	return r != nil && r.Shadow
}

// secureURL accepts https, and plain http only to this machine: tokens
// must never cross a network unencrypted.
func secureURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	switch u.Hostname() {
	case "127.0.0.1", "::1", "localhost":
		return u.Scheme == "https" || u.Scheme == "http"
	}
	return u.Scheme == "https"
}
