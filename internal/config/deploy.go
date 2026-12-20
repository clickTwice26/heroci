package config

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Deploy providers built into heroci.
const (
	ProviderRelease = "release"
	ProviderScript  = "script"
	ProviderSSH     = "ssh"
	ProviderDocker  = "docker"
	ProviderCompose = "compose"
	ProviderK8s     = "kubernetes"
	ProviderHelm    = "helm"
	ProviderNomad   = "nomad"
	ProviderPlugin  = "plugin"

	ProviderCloudRun = "cloud_run"
	ProviderECS      = "ecs"
)

// providers lists the providers for messages.
var providers = []string{ProviderRelease, ProviderScript, ProviderSSH, ProviderDocker, ProviderCompose, ProviderK8s, ProviderHelm, ProviderNomad, ProviderCloudRun, ProviderECS, ProviderPlugin}

// imageRef is a lowercase image repository, as docker requires.
var imageRef = regexp.MustCompile(`^[a-z0-9][a-z0-9._/:-]*[a-z0-9]$`)

// sshHost is "user@host[:port]". It may not start with "-", so a host can
// never be read as an ssh option.
var sshHost = regexp.MustCompile(`^([A-Za-z0-9._-]+@)?[A-Za-z0-9][A-Za-z0-9.-]*(:[0-9]{1,5})?$`)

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

	c.checkProviderBlocks(p, d)
	c.checkStrategy(p, d)
	switch d.Provider {
	case ProviderRelease:
		c.checkRelease(p, d)
	case ProviderScript:
		c.checkScript(p, d)
	case ProviderSSH:
		c.checkRelease(p, d)
		c.checkSSH(at(p, "ssh"), d.SSH)
	case ProviderDocker:
		c.checkDocker(at(p, "docker"), d.Docker)
	case ProviderCompose:
		c.checkCompose(at(p, "compose"), d.Compose)
	case ProviderK8s:
		c.checkKubernetes(at(p, "kubernetes"), d.Kubernetes)
	case ProviderHelm:
		c.checkHelm(at(p, "helm"), d.Helm)
	case ProviderNomad:
		c.checkNomad(at(p, "nomad"), d.Nomad)
	case ProviderCloudRun:
		c.checkCloudRun(at(p, "cloud_run"), d.CloudRun)
	case ProviderECS:
		c.checkECS(at(p, "ecs"), d.ECS)
	case ProviderPlugin:
		c.checkPlugin(at(p, "plugin"), d.Plugin)
	case "":
		c.add(errcode.ConfigInvalid, at(p, "provider"), "is required: one of %s", strings.Join(providers, ", "))
	default:
		c.add(errcode.ConfigInvalid, at(p, "provider"), "unknown provider %q; use one of %s", d.Provider, strings.Join(providers, ", "))
	}
}

// checkProviderBlocks refuses a provider's block under another provider,
// which would be silently ignored.
func (c *checker) checkProviderBlocks(p []string, d *Deploy) {
	blocks := map[string]bool{ProviderScript: d.Script != nil, ProviderSSH: d.SSH != nil, ProviderDocker: d.Docker != nil, ProviderCompose: d.Compose != nil, ProviderK8s: d.Kubernetes != nil,
		ProviderHelm: d.Helm != nil, ProviderNomad: d.Nomad != nil,
		ProviderCloudRun: d.CloudRun != nil, ProviderECS: d.ECS != nil,
		ProviderPlugin: d.Plugin != nil}
	for _, name := range sortedKeys(blocks) {
		if blocks[name] && d.Provider != name {
			c.add(errcode.ConfigInvalid, at(p, name), "only the %s provider uses `%s:`", name, name)
		}
	}
}

func (c *checker) checkSSH(p []string, s *SSH) {
	if s == nil || len(s.Hosts) == 0 {
		c.add(errcode.ConfigInvalid, p, "the ssh provider needs `ssh.hosts`, e.g. [deploy@web1.example.com]")
		return
	}
	for i, h := range s.Hosts {
		if !sshHost.MatchString(h) {
			c.add(errcode.ConfigInvalid, at(p, "hosts", fmt.Sprintf("[%d]", i)), "%q is not user@host or user@host:port", h)
		}
	}
	if s.Batch < 0 || s.CheckTimeout < 0 {
		c.add(errcode.ConfigInvalid, p, "batch and check_timeout must be positive")
	}
}

func (c *checker) checkRelease(p []string, d *Deploy) {
	if len(d.Files) == 0 {
		c.add(errcode.ConfigInvalid, p, "the %s provider needs `files:` to copy into each release", d.Provider)
	}
	for i, file := range d.Files {
		// Files come from the repository; a path leaving it could copy server files.
		clean := path.Clean(filepath.ToSlash(file))
		if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
			c.add(errcode.ConfigInvalid, at(p, "files", fmt.Sprintf("[%d]", i)), "%q must be a path inside the repository", file)
		}
	}
	if !filepath.IsAbs(d.To) {
		c.add(errcode.ConfigInvalid, at(p, "to"), "the %s provider needs `to:`, an absolute directory such as /srv/myapp", d.Provider)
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

func (c *checker) checkDocker(p []string, d *Docker) {
	if d == nil || !namePattern.MatchString(d.Name) {
		c.add(errcode.ConfigInvalid, p, "the docker provider needs `docker.name`, the container name (letters, digits, '-', '_')")
		return
	}
	last := d.Image[strings.LastIndex(d.Image, "/")+1:]
	if d.Image != "" && (!imageRef.MatchString(d.Image) || strings.ContainsAny(last, ":@")) {
		c.add(errcode.ConfigInvalid, at(p, "image"), "%q is not a lowercase image name without a tag", d.Image)
	}
	for key, value := range map[string]string{"context": d.Context, "dockerfile": d.Dockerfile} {
		if value != "" && !insideRepo(value) {
			c.add(errcode.ConfigInvalid, at(p, key), "%q must be a path inside the repository", value)
		}
	}
	c.checkEnv(at(p, "env"), d.Env)
	for _, list := range [][]string{d.Ports, d.Volumes} {
		for _, v := range list {
			if strings.HasPrefix(v, "-") {
				c.add(errcode.ConfigInvalid, p, "%q may not start with '-'", v)
			}
		}
	}
}

// insideRepo reports whether a relative path stays in the repository.
func insideRepo(file string) bool {
	clean := path.Clean(filepath.ToSlash(file))
	return !path.IsAbs(clean) && clean != ".." && !strings.HasPrefix(clean, "../")
}

func (c *checker) checkCompose(p []string, d *Compose) {
	if d == nil || !composeProject.MatchString(d.Project) {
		c.add(errcode.ConfigInvalid, p, "the compose provider needs `compose.project`: lowercase letters, digits, '-' and '_'")
		return
	}
	for i, f := range d.Files {
		if !insideRepo(f) {
			c.add(errcode.ConfigInvalid, at(p, "files", fmt.Sprintf("[%d]", i)), "%q must be a path inside the repository", f)
		}
	}
}

// composeProject is what compose accepts as a project name.
var composeProject = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

func (c *checker) checkKubernetes(p []string, k *Kubernetes) {
	if k == nil || (len(k.Manifests) == 0) == (k.Kustomize == "") {
		c.add(errcode.ConfigInvalid, p, "the kubernetes provider needs either `kubernetes.manifests` or `kubernetes.kustomize`")
		return
	}
	for _, f := range append(slices.Clone(k.Manifests), k.Kustomize) {
		if f != "" && !insideRepo(f) {
			c.add(errcode.ConfigInvalid, p, "%q must be a path inside the repository", f)
		}
	}
	for _, v := range []string{k.Namespace, k.Context} {
		if strings.HasPrefix(v, "-") {
			c.add(errcode.ConfigInvalid, p, "%q may not start with '-'", v)
		}
	}
	for _, w := range k.Wait {
		if !workloadRef.MatchString(w) {
			c.add(errcode.ConfigInvalid, at(p, "wait"), "%q is not kind/name, e.g. deployment/web", w)
		}
	}
	if k.WaitTimeout < 0 {
		c.add(errcode.ConfigInvalid, at(p, "wait_timeout"), "must be positive")
	}
}

var workloadRef = regexp.MustCompile(`^(deployment|statefulset|daemonset)/[a-z0-9][a-z0-9.-]*$`)
