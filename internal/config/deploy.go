package config

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Deploy providers built into heroci.
const (
	ProviderRelease = "release"
	ProviderScript  = "script"
)

// DeployNames returns the environment names of f, sorted.
func DeployNames(f *File) []string {
	return sortedKeys(f.Deploy)
}

func (c *checker) checkDeploy(f *File, env string) {
	p := []string{"deploy", env}
	d := f.Deploy[env]
	if d == nil {
		c.add(errcode.ConfigInvalid, p, "deploy is empty; add `provider:`")
		return
	}
	if !namePattern.MatchString(env) {
		c.add(errcode.ConfigInvalid, p, "environment name may only use letters, digits, '-' and '_'")
	}
	if d.Approval != "" && d.Approval != "required" {
		c.add(errcode.ConfigInvalid, at(p, "approval"), "must be \"required\" (or left out)")
	}
	if d.ApprovalTimeout < 0 {
		c.add(errcode.ConfigInvalid, at(p, "approval_timeout"), "must be positive")
	}
	for _, need := range d.Needs {
		if !hasKey(f.Jobs, need) {
			c.add(errcode.UnknownJob, at(p, "needs"), "unknown job %q", need)
		}
	}
	c.checkIf(at(p, "when"), d.When)
	c.checkSecrets(at(p, "secrets"), d.Secrets)
	if d.Timeout < 0 {
		c.add(errcode.ConfigInvalid, at(p, "timeout"), "must be positive")
	}
	if d.Keep < 0 {
		c.add(errcode.ConfigInvalid, at(p, "keep"), "must be positive")
	}
	c.checkHealth(at(p, "health"), d.Health)

	switch d.Provider {
	case ProviderRelease:
		c.checkRelease(p, d)
	case ProviderScript:
		c.checkScript(p, d)
	case "":
		c.add(errcode.ConfigInvalid, at(p, "provider"), "is required: %q or %q", ProviderRelease, ProviderScript)
	default:
		c.add(errcode.ConfigInvalid, at(p, "provider"), "unknown provider %q; use %q or %q", d.Provider, ProviderRelease, ProviderScript)
	}
}

func (c *checker) checkRelease(p []string, d *Deploy) {
	if len(d.Files) == 0 {
		c.add(errcode.ConfigInvalid, p, "the release provider needs `files:` to copy into each release")
	}
	for i, file := range d.Files {
		// Files come from the repository; a path leaving it could copy server files.
		clean := path.Clean(filepath.ToSlash(file))
		if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
			c.add(errcode.ConfigInvalid, at(p, "files", fmt.Sprintf("[%d]", i)), "%q must be a path inside the repository", file)
		}
	}
	if !filepath.IsAbs(d.To) {
		c.add(errcode.ConfigInvalid, at(p, "to"), "the release provider needs `to:`, an absolute directory such as /srv/myapp")
	}
	if d.Script != nil {
		c.add(errcode.ConfigInvalid, at(p, "script"), "only the script provider uses `script:`")
	}
}

func (c *checker) checkScript(p []string, d *Deploy) {
	if d.Script == nil || d.Script.Activate == "" || d.Script.Rollback == "" {
		c.add(errcode.ConfigInvalid, at(p, "script"), "the script provider needs `script.activate` and `script.rollback`")
	}
	if len(d.Files) > 0 || d.To != "" {
		c.add(errcode.ConfigInvalid, p, "`files:` and `to:` belong to the release provider")
	}
}

func (c *checker) checkHealth(p []string, h *Health) {
	if h == nil {
		return
	}
	set := 0
	for _, v := range []string{h.URL, h.TCP, h.Command} {
		if v != "" {
			set++
		}
	}
	if set != 1 {
		c.add(errcode.ConfigInvalid, p, "set exactly one of `url`, `tcp` and `command`")
	}
	if h.URL != "" && !strings.HasPrefix(h.URL, "http://") && !strings.HasPrefix(h.URL, "https://") {
		c.add(errcode.ConfigInvalid, at(p, "url"), "must start with http:// or https://")
	}
	if h.Timeout < 0 || h.StableFor < 0 || h.Interval < 0 {
		c.add(errcode.ConfigInvalid, p, "durations must be positive")
	}
}
