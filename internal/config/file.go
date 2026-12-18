package config

import (
	"fmt"
	"time"

	"gopkg.in/yaml.v3"
)

// FileName is the pipeline file heroci looks for in a repository.
const FileName = "hero.yml"

// SupportedVersion is the only value of `version:` this binary understands.
const SupportedVersion = 1

// File is a parsed hero.yml.
type File struct {
	Version int               `yaml:"version"`
	On      Triggers          `yaml:"on"`
	Env     map[string]string `yaml:"env"`
	// Concurrency keeps runs of one group from running at the same time.
	Concurrency *Concurrency `yaml:"concurrency"`
	// Cache is kept for every job; jobs can add their own.
	Cache  []*Cache           `yaml:"cache"`
	Jobs   map[string]*Job    `yaml:"jobs"`
	Deploy map[string]*Deploy `yaml:"deploy"` // environment name → how to deploy there
}

// Triggers says which events start the pipeline on the server.
// `hero run` on a laptop ignores them and runs what you ask for.
type Triggers struct {
	Push        *BranchFilter `yaml:"push"`
	PullRequest *BranchFilter `yaml:"pull_request"`
	Tag         []string      `yaml:"tag"`      // tag name patterns, e.g. "v*"
	Schedule    []string      `yaml:"schedule"` // cron expressions in UTC; runs the default branch
	Manual      *Manual       `yaml:"manual"`   // runs asked for by a person
}

// Manual describes runs started by hand (`hero run`, `hero run --remote`).
// Manual runs always run; Inputs lets people pass values to them.
type Manual struct {
	Inputs map[string]*Input `yaml:"inputs"`
}

// Input is one value a manual run can be given with --input name=value.
// Steps see it as $HERO_INPUT_<NAME>, and `if:` as inputs.<name>.
type Input struct {
	Description string   `yaml:"description"`
	Default     string   `yaml:"default"`
	Options     []string `yaml:"options"`  // allowed values; empty means any
	Required    bool     `yaml:"required"` // must be given; Default is ignored
}

// Concurrency names a group of runs of which only one runs at a time,
// on the server. A newer run waits for the running one, or cancels it
// with CancelInProgress; an older run still waiting is cancelled.
type Concurrency struct {
	// Group may use ${branch}, ${event} and ${repo}, e.g. "deploy-${branch}".
	Group            string `yaml:"group"`
	CancelInProgress bool   `yaml:"cancel_in_progress"`
}

// Cache is a set of directories kept between runs on the server, such as
// node_modules. It is restored before a job's steps when the files
// matching Key are unchanged, and saved after the job succeeds otherwise.
type Cache struct {
	Key   []string `yaml:"key"`   // file patterns, e.g. [package-lock.json]
	Paths []string `yaml:"paths"` // directories or files, relative to the repository
}

// Artifacts are files a job leaves behind on the server, such as a built
// binary or test reports, for `hero artifacts` to download.
type Artifacts struct {
	Paths     []string `yaml:"paths"`     // files or directories, relative to the repository
	When      string   `yaml:"when"`      // "success" (default), "failure" or "always"
	Retention Duration `yaml:"retention"` // how long to keep them (default 30 days)
}

// Container runs a job's steps inside an image, with the checkout
// mounted at the same path. Written as `container: golang:1.27` or
// `container: { image: golang:1.27 }`.
type Container struct {
	Image string `yaml:"image"`
}

// UnmarshalYAML accepts the short form, a plain image name.
func (c *Container) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		c.Image = node.Value
		return nil
	}
	type plain Container
	return node.Decode((*plain)(c))
}

// Service is a container started before a job's steps and removed after,
// such as a database for the tests. Steps in a container reach it by its
// name; steps on the host reach its ports on 127.0.0.1.
type Service struct {
	Image  string            `yaml:"image"`
	Env    map[string]string `yaml:"env"`
	Ports  []int             `yaml:"ports"`  // container ports to publish on 127.0.0.1 for host steps
	Health string            `yaml:"health"` // command run in the service until it exits 0
}

// ArtifactWhen are the values of artifacts.when.
var ArtifactWhen = []string{"success", "failure", "always"}

// GroupVars are the names a concurrency group may use as ${name}.
var GroupVars = []string{"branch", "event", "repo"}

// BranchFilter limits a trigger to some branches and changed paths.
// Empty lists mean "any".
type BranchFilter struct {
	Branches []string `yaml:"branches"`
	Paths    []string `yaml:"paths"`
}

// Job is a group of steps that run in order in one workspace.
type Job struct {
	Needs        []string            `yaml:"needs"`
	If           string              `yaml:"if"`
	RunsOn       []string            `yaml:"runs_on"` // labels the machine must have, e.g. [linux, arm64]
	Env          map[string]string   `yaml:"env"`
	Matrix       map[string][]string `yaml:"matrix"`
	Timeout      Duration            `yaml:"timeout"`
	AllowFailure bool                `yaml:"allow_failure"`
	WorkingDir   string              `yaml:"working_dir"`
	Secrets      []string            `yaml:"secrets"`   // names given to every step, from the server's secret store
	Cache        []*Cache            `yaml:"cache"`     // directories kept between runs, on the server
	Artifacts    *Artifacts          `yaml:"artifacts"` // files kept after the job, to download
	Container    *Container          `yaml:"container"` // run the steps in this image
	Services     map[string]*Service `yaml:"services"`  // containers started for the job, by name
	Steps        []*Step             `yaml:"steps"`
}

// Step is one shell command.
type Step struct {
	Name         string            `yaml:"name"`
	Run          string            `yaml:"run"`
	If           string            `yaml:"if"`
	Env          map[string]string `yaml:"env"`
	Timeout      Duration          `yaml:"timeout"`
	AllowFailure bool              `yaml:"allow_failure"`
	WorkingDir   string            `yaml:"working_dir"`
	// Inputs are file patterns. When set, the step is skipped if the files
	// matching them, the command and its env are the same as at the step's
	// last success.
	Inputs []string `yaml:"inputs"`
}

// Deploy says how to deploy a successful run to one environment. Deploys
// run on the server, after the jobs they need succeeded.
type Deploy struct {
	Needs    []string `yaml:"needs"`    // jobs that must succeed first (default: all)
	When     string   `yaml:"when"`     // expression; deploy only when true, e.g. "branch == 'main'"
	Provider string   `yaml:"provider"` // release, script, ssh, docker, compose, kubernetes, helm, nomad or plugin
	Timeout  Duration `yaml:"timeout"`  // whole deploy, health checks included (default 30m)
	Health   *Health  `yaml:"health"`   // must pass, or the deploy is rolled back
	Secrets  []string `yaml:"secrets"`  // names given to the deploy commands
	// Approval "required" makes the run wait, after its jobs, until a
	// person runs `hero approve` (or `hero reject`).
	Approval        string   `yaml:"approval"`
	ApprovalTimeout Duration `yaml:"approval_timeout"` // how long to wait (default 24h); then the deploy is not done

	// release provider: atomic symlink releases.
	Files   []string `yaml:"files"`   // paths in the repository, copied into each release
	To      string   `yaml:"to"`      // absolute directory: releases/ and the current symlink
	Migrate string   `yaml:"migrate"` // command run in the new release before it goes live
	Restart string   `yaml:"restart"` // command run after the switch, e.g. "sudo systemctl restart app"
	Keep    int      `yaml:"keep"`    // releases to keep (default 5); the last good one is always kept

	// script provider: your own commands, with heroci's lock, health check and rollback.
	Script *Script `yaml:"script"`
	// ssh provider: release-style deploys (files, to, restart, keep) on other hosts.
	SSH *SSH `yaml:"ssh"`
	// docker provider: build an image per release, replace the container.
	Docker *Docker `yaml:"docker"`
	// compose provider: docker compose / podman compose stacks.
	Compose *Compose `yaml:"compose"`
	// kubernetes provider: kubectl apply, then wait for the rollouts.
	Kubernetes *Kubernetes `yaml:"kubernetes"`
	// helm provider: helm upgrade --install, rolled back by revision.
	Helm *Helm `yaml:"helm"`
	// nomad provider: nomad job run with each release's job file.
	Nomad *Nomad `yaml:"nomad"`
	// plugin provider: a hero-provider-<name> program on the server.
	Plugin *Plugin `yaml:"plugin"`

	// Strategy runs the new release next to the live one and moves the
	// traffic with a reverse proxy (docker and script providers).
	Strategy *Strategy `yaml:"strategy"`
}

// Strategy is a zero-downtime rollout. Releases take turns in two slots,
// blue and green, each listening on its own address; the proxy sends the
// traffic to the live slot. The other slot keeps the previous release
// running, so rolling back is a proxy switch.
type Strategy struct {
	Type     string   `yaml:"type"`      // blue_green or canary
	Blue     string   `yaml:"blue"`      // host:port the blue slot listens on
	Green    string   `yaml:"green"`     // host:port the green slot listens on
	Steps    []int    `yaml:"steps"`     // canary: percent of traffic to the new release, in order; default [10, 50]
	StepTime Duration `yaml:"step_time"` // canary: how long each step is watched; default 1m
	Proxy    *Proxy   `yaml:"proxy"`
}

// Proxy says how heroci moves the traffic.
type Proxy struct {
	Type   string `yaml:"type"`   // caddy, nginx, haproxy or traefik
	Admin  string `yaml:"admin"`  // caddy: admin API address; default http://127.0.0.1:2019
	ID     string `yaml:"id"`     // caddy: the @id of your reverse_proxy handler
	File   string `yaml:"file"`   // nginx, haproxy, traefik: the file heroci owns and rewrites
	Name   string `yaml:"name"`   // nginx upstream, haproxy backend or traefik service name
	Check  string `yaml:"check"`  // nginx, haproxy: tests the new file, e.g. "nginx -t"
	Reload string `yaml:"reload"` // nginx, haproxy: loads it, e.g. "sudo systemctl reload nginx"
}

// Plugin names an outside provider: heroci runs hero-provider-<name>
// from the server's PATH, and passes With to it unchanged.
type Plugin struct {
	Name string         `yaml:"name"`
	With map[string]any `yaml:"with"`
}

// Nomad holds the nomad provider's settings. ${HERO_RELEASE} and
// ${HERO_SHA} in the job file are replaced; Nomad's own ${...} stay.
// The cluster address and token come from NOMAD_ADDR and NOMAD_TOKEN
// (put the token in the deploy's secrets).
type Nomad struct {
	Job       string `yaml:"job"`       // job file in the repository (required)
	Namespace string `yaml:"namespace"` // default: the job's
	Region    string `yaml:"region"`
}

// Helm holds the helm provider's settings. In set values, ${HERO_RELEASE}
// and ${HERO_SHA} are replaced; hero.release and hero.sha are always set.
type Helm struct {
	Chart     string            `yaml:"chart"`     // folder in the repository, repo/name, or oci://...
	Version   string            `yaml:"version"`   // chart version, for a chart from a repository
	Release   string            `yaml:"release"`   // helm release name (required)
	Namespace string            `yaml:"namespace"` // default: the kubeconfig's
	Context   string            `yaml:"context"`   // kubeconfig context
	Values    []string          `yaml:"values"`    // values files in the repository
	Set       map[string]string `yaml:"set"`       // --set-string key=value
	Timeout   Duration          `yaml:"timeout"`   // for the rollout; default 5m
}

// Kubernetes holds the kubernetes provider's settings. ${HERO_RELEASE}
// and ${HERO_SHA} in the manifests are replaced; nothing else is.
type Kubernetes struct {
	Manifests   []string `yaml:"manifests"`    // YAML files or folders in the repository
	Kustomize   string   `yaml:"kustomize"`    // or: a kustomization folder in the repository
	Namespace   string   `yaml:"namespace"`    // default: the kubeconfig's
	Context     string   `yaml:"context"`      // kubeconfig context; default: the current one
	Wait        []string `yaml:"wait"`         // e.g. deployment/web; default: every Deployment, StatefulSet and DaemonSet
	WaitTimeout Duration `yaml:"wait_timeout"` // for each rollout; default 5m
}

// Compose holds the compose provider's settings. The compose files see
// HERO_RELEASE and HERO_SHA, so images can be tagged per release
// (image: app:${HERO_RELEASE}). Each release's files are kept, so rolling
// back brings up exactly what ran before.
type Compose struct {
	Project string   `yaml:"project"` // compose project name (required)
	Files   []string `yaml:"files"`   // in the repository; default [compose.yaml]
}

// Docker holds the docker provider's settings. Each release is built as
// <image>:<release ID>, so rolling back runs an image that already exists.
type Docker struct {
	Name       string            `yaml:"name"`       // container name (required)
	Image      string            `yaml:"image"`      // image repository; default hero/<name>
	Context    string            `yaml:"context"`    // build context in the repository; default "."
	Dockerfile string            `yaml:"dockerfile"` // relative to the repository; default <context>/Dockerfile
	Ports      []string          `yaml:"ports"`      // published, e.g. "127.0.0.1:8080:8080"
	Env        map[string]string `yaml:"env"`        // container environment (secrets: use the deploy's secrets:)
	Volumes    []string          `yaml:"volumes"`    // e.g. "/srv/data:/data"
	Network    string            `yaml:"network"`
	Port       int               `yaml:"port"` // with a strategy: the port the app listens on in the container
}

// SSH holds the hosts of the ssh provider. heroci uses the ssh command
// of the server's hero user, with its keys and known_hosts.
type SSH struct {
	Hosts        []string `yaml:"hosts"`         // "user@host" or "user@host:port"
	Batch        int      `yaml:"batch"`         // hosts switched at a time; 0: all at once
	Check        string   `yaml:"check"`         // run on each host after its switch, until it exits 0
	CheckTimeout Duration `yaml:"check_timeout"` // default 60s; then the deploy rolls back
}

// Script holds the commands of the script provider. Each runs with
// HERO_RELEASE (release ID) and HERO_SHA in its environment.
type Script struct {
	Prepare  string `yaml:"prepare"`  // build/upload, no traffic change
	Activate string `yaml:"activate"` // switch traffic to the release (required)
	Rollback string `yaml:"rollback"` // switch back to $HERO_RELEASE (required)
}

// Health is how to tell a deploy worked. Exactly one of URL, TCP and
// Command is set.
type Health struct {
	URL       string   `yaml:"url"`        // GET must answer 2xx
	TCP       string   `yaml:"tcp"`        // host:port must accept connections
	Command   string   `yaml:"command"`    // must exit 0
	Timeout   Duration `yaml:"timeout"`    // to become healthy (default 60s)
	StableFor Duration `yaml:"stable_for"` // must then stay healthy this long (default 10s)
	Interval  Duration `yaml:"interval"`   // between checks (default 1s)
}

// Duration is a time.Duration written as "90s", "15m" or "1h30m" in YAML.
type Duration time.Duration

// UnmarshalYAML implements yaml.Unmarshaler.
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	parsed, err := time.ParseDuration(node.Value)
	if err != nil {
		return &valueError{fmt.Sprintf("line %d: %q is not a duration (examples: 90s, 15m, 1h)", node.Line, node.Value)}
	}
	*d = Duration(parsed)
	return nil
}

// valueError is a well-formed YAML value that has the wrong content,
// as opposed to broken YAML syntax.
type valueError struct{ msg string }

func (e *valueError) Error() string { return e.msg }

// MarshalYAML implements yaml.Marshaler, so durations print as "15m0s".
func (d Duration) MarshalYAML() (any, error) {
	return time.Duration(d).String(), nil
}
