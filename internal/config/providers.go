package config

import (
	"regexp"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Checks for the helm, nomad and plugin providers' settings.

// dnsLabel is a Kubernetes object name, as helm requires for releases.
var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,51}[a-z0-9])?$`)

// helmKey is a --set key: dotted names and list indexes.
var helmKey = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.\[\]-]*$`)

func (c *checker) checkHelm(p []string, h *Helm) {
	if h == nil || h.Chart == "" || !dnsLabel.MatchString(h.Release) {
		c.add(errcode.ConfigInvalid, p, "the helm provider needs `helm.chart` and `helm.release` (lowercase letters, digits and '-')")
		return
	}
	if !strings.HasPrefix(h.Chart, "oci://") && !insideRepo(h.Chart) {
		c.add(errcode.ConfigInvalid, at(p, "chart"), "%q must be a folder in the repository, repo/name or oci://...", h.Chart)
	}
	for _, f := range h.Values {
		if !insideRepo(f) {
			c.add(errcode.ConfigInvalid, at(p, "values"), "%q must be a path inside the repository", f)
		}
	}
	for _, k := range sortedKeys(h.Set) {
		if !helmKey.MatchString(k) {
			c.add(errcode.ConfigInvalid, at(p, "set", k), "%q is not a helm value key, e.g. image.tag", k)
		}
	}
	c.noFlags(p, h.Chart, h.Version, h.Namespace, h.Context)
	if h.Timeout < 0 {
		c.add(errcode.ConfigInvalid, at(p, "timeout"), "must be positive")
	}
}

func (c *checker) checkNomad(p []string, n *Nomad) {
	if n == nil || n.Job == "" {
		c.add(errcode.ConfigInvalid, p, "the nomad provider needs `nomad.job`, the job file in the repository")
		return
	}
	if !insideRepo(n.Job) {
		c.add(errcode.ConfigInvalid, at(p, "job"), "%q must be a path inside the repository", n.Job)
	}
	c.noFlags(p, n.Namespace, n.Region)
}

// pluginName becomes part of a program name, so it is kept plain.
var pluginName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func (c *checker) checkPlugin(p []string, pl *Plugin) {
	if pl == nil || !pluginName.MatchString(pl.Name) {
		c.add(errcode.ConfigInvalid, p, "the plugin provider needs `plugin.name` (lowercase letters, digits and '-'); heroci runs hero-provider-<name>")
	}
}

// noFlags refuses values a command line would read as an option.
func (c *checker) noFlags(p []string, values ...string) {
	for _, v := range values {
		if strings.HasPrefix(v, "-") {
			c.add(errcode.ConfigInvalid, p, "%q may not start with '-'", v)
		}
	}
}
