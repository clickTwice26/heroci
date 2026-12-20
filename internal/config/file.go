package config

import (
	"fmt"
	"strings"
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
	On      Triggers          `yaml:"on,omitempty"`
	Env     map[string]string `yaml:"env,omitempty"`
	// Concurrency keeps runs of one group from running at the same time.
	Concurrency *Concurrency `yaml:"concurrency,omitempty"`
	// Cache is kept for every job; jobs can add their own.
	Cache  []*Cache           `yaml:"cache,omitempty"`
	Jobs   map[string]*Job    `yaml:"jobs,omitempty"`
	Deploy map[string]*Deploy `yaml:"deploy,omitempty"` // environment name → how to deploy there
}

// Triggers says which events start the pipeline on the server.
// `hero run` on a laptop ignores them and runs what you ask for.
type Triggers struct {
	Push        *BranchFilter `yaml:"push,omitempty"`
	PullRequest *BranchFilter `yaml:"pull_request,omitempty"`
	Tag         []string      `yaml:"tag,omitempty"`      // tag name patterns, e.g. "v*"
	Schedule    []string      `yaml:"schedule,omitempty"` // cron expressions in UTC; runs the default branch
	Manual      *Manual       `yaml:"manual,omitempty"`   // runs asked for by a person
	After       []*After      `yaml:"after,omitempty"`    // runs after another repository's runs
}

// After starts a run of the default branch when a run of another
// repository on the same server finishes, as GitHub's workflow_run does
// for workflows. For example, rebuild an app when its library passes:
//
//	after: [{repo: acme/lib, branches: [main]}]
type After struct {
	Repo     string   `yaml:"repo"`               // owner/name, in the server's server.yml
	Branches []string `yaml:"branches,omitempty"` // its runs on these branches; none: any
	Status   []string `yaml:"status,omitempty"`   // success and/or failed; default success
}

// AfterStatus are the values of after.status.
var AfterStatus = []string{"success", "failed"}

// Statuses returns a.Status, or its default.
func (a *After) Statuses() []string {
	if len(a.Status) == 0 {
		return []string{"success"}
	}
	return a.Status
}

// Manual describes runs started by hand (`hero run`, `hero run --remote`).
// Manual runs always run; Inputs lets people pass values to them.
type Manual struct {
	Inputs map[string]*Input `yaml:"inputs,omitempty"`
}

// Input is one value a manual run can be given with --input name=value.
// Steps see it as $HERO_INPUT_<NAME>, and `if:` as inputs.<name>.
type Input struct {
	Description string   `yaml:"description,omitempty"`
	Default     string   `yaml:"default,omitempty"`
	Options     []string `yaml:"options,omitempty"`  // allowed values; empty means any
	Required    bool     `yaml:"required,omitempty"` // must be given; Default is ignored
}

// Concurrency names a group of runs of which only one runs at a time,
// on the server. A newer run waits for the running one, or cancels it
// with CancelInProgress; an older run still waiting is cancelled.
type Concurrency struct {
	// Group may use ${branch}, ${event} and ${repo}, e.g. "deploy-${branch}".
	Group            string `yaml:"group,omitempty"`
	CancelInProgress bool   `yaml:"cancel_in_progress,omitempty"`
}

// Cache is a set of directories kept between runs on the server, such as
// node_modules. It is restored before a job's steps when the files
// matching Key are unchanged, and saved after the job succeeds otherwise.
type Cache struct {
	Key   []string `yaml:"key,omitempty"`   // file patterns, e.g. [package-lock.json]
	Paths []string `yaml:"paths,omitempty"` // directories or files, relative to the repository
}

// Artifacts are files a job leaves behind on the server, such as a built
// binary or test reports, for `hero artifacts` to download.
type Artifacts struct {
	Paths     []string `yaml:"paths,omitempty"`     // files or directories, relative to the repository
	When      string   `yaml:"when,omitempty"`      // "success" (default), "failure" or "always"
	Retention Duration `yaml:"retention,omitempty"` // how long to keep them (default 30 days)
}

// Container runs a job's steps inside an image, with the checkout
// mounted at the same path. Written as `container: golang:1.27` or
// `container: { image: golang:1.27 }`.
type Container struct {
	Image string `yaml:"image,omitempty"`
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

// MarshalYAML writes the short form, which is all a Container holds.
func (c Container) MarshalYAML() (any, error) {
	return c.Image, nil
}

// Service is a container started before a job's steps and removed after,
// such as a database for the tests. Steps in a container reach it by its
// name; steps on the host reach its ports on 127.0.0.1.
type Service struct {
	Image  string            `yaml:"image,omitempty"`
	Env    map[string]string `yaml:"env,omitempty"`
	Ports  []int             `yaml:"ports,omitempty"`  // container ports to publish on 127.0.0.1 for host steps
	Health string            `yaml:"health,omitempty"` // command run in the service until it exits 0
}

// ArtifactWhen are the values of artifacts.when.
var ArtifactWhen = []string{"success", "failure", "always"}

// GroupVars are the names a concurrency group may use as ${name}.
var GroupVars = []string{"branch", "event", "repo"}

// BranchFilter limits a trigger to some branches and changed paths.
// Empty lists mean "any".
type BranchFilter struct {
	Branches []string `yaml:"branches,omitempty"`
	Paths    []string `yaml:"paths,omitempty"`
}

// Job is a group of steps that run in order in one workspace.
type Job struct {
	Needs        []string            `yaml:"needs,omitempty"`
	If           string              `yaml:"if,omitempty"`
	RunsOn       []string            `yaml:"runs_on,omitempty"` // labels the machine must have, e.g. [linux, arm64]
	Env          map[string]string   `yaml:"env,omitempty"`
	Matrix       Matrix              `yaml:"matrix,omitempty"`
	Timeout      Duration            `yaml:"timeout,omitempty"`
	AllowFailure bool                `yaml:"allow_failure,omitempty"`
	WorkingDir   string              `yaml:"working_dir,omitempty"`
	Secrets      []string            `yaml:"secrets,omitempty"`   // names given to every step, from the server's secret store
	Cache        []*Cache            `yaml:"cache,omitempty"`     // directories kept between runs, on the server
	Artifacts    *Artifacts          `yaml:"artifacts,omitempty"` // files kept after the job, to download
	Container    *Container          `yaml:"container,omitempty"` // run the steps in this image
	Services     map[string]*Service `yaml:"services,omitempty"`  // containers started for the job, by name
	// IDToken lets the job ask the server for OIDC ID tokens, to log in
	// to a cloud without a stored key.
	IDToken bool    `yaml:"id_token,omitempty"`
	Steps   []*Step `yaml:"steps,omitempty"`
}

// Step is one shell command.
type Step struct {
	Name string `yaml:"name,omitempty"`
	// ID names the step, for its outputs: later steps of the job get an
	// action's outputs, or what a run: step wrote to $HERO_OUTPUT, as
	// HERO_STEPS_<ID>_<NAME> and steps.<id>.outputs.<name> in if:.
	ID  string `yaml:"id,omitempty"`
	Run string `yaml:"run,omitempty"`
	// Uses runs a GitHub Actions action instead of Run: owner/repo@version,
	// ./path in the repository, or docker://image. With are its inputs.
	Uses         string            `yaml:"uses,omitempty"`
	With         map[string]string `yaml:"with,omitempty"`
	If           string            `yaml:"if,omitempty"`
	Env          map[string]string `yaml:"env,omitempty"`
	Timeout      Duration          `yaml:"timeout,omitempty"`
	AllowFailure bool              `yaml:"allow_failure,omitempty"`
	WorkingDir   string            `yaml:"working_dir,omitempty"`
	// Inputs are file patterns. When set, the step is skipped if the files
	// matching them, the command and its env are the same as at the step's
	// last success.
	Inputs []string `yaml:"inputs,omitempty"`
}

// Deploy says how to deploy a successful run to one environment. Deploys
// run on the server, after the jobs they need succeeded.
type Deploy struct {
	Needs    []string `yaml:"needs,omitempty"`    // jobs that must succeed first (default: all)
	When     string   `yaml:"when,omitempty"`     // expression; deploy only when true, e.g. "branch == 'main'"
	Provider string   `yaml:"provider,omitempty"` // release, script, ssh, docker, compose, kubernetes, helm, nomad, cloud_run, ecs or plugin
	Timeout  Duration `yaml:"timeout,omitempty"`  // whole deploy, health checks included (default 30m)
	Health   *Health  `yaml:"health,omitempty"`   // must pass, or the deploy is rolled back
	Secrets  []string `yaml:"secrets,omitempty"`  // names given to the deploy commands
	// Approval "required" makes the run wait, after its jobs, until a
	// person runs `hero approve` (or `hero reject`).
	Approval        string   `yaml:"approval,omitempty"`
	ApprovalTimeout Duration `yaml:"approval_timeout,omitempty"` // how long to wait (default 24h); then the deploy is not done

	// release provider: atomic symlink releases.
	Files   []string `yaml:"files,omitempty"`   // paths in the repository, copied into each release
	To      string   `yaml:"to,omitempty"`      // absolute directory: releases/ and the current symlink
	Migrate string   `yaml:"migrate,omitempty"` // command run in the new release before it goes live
	Restart string   `yaml:"restart,omitempty"` // command run after the switch, e.g. "hero app restart app" (see hero app allow)
	Keep    int      `yaml:"keep,omitempty"`    // releases to keep (default 5); the last good one is always kept

	// script provider: your own commands, with heroci's lock, health check and rollback.
	Script *Script `yaml:"script,omitempty"`
	// ssh provider: release-style deploys (files, to, restart, keep) on other hosts.
	SSH *SSH `yaml:"ssh,omitempty"`
	// docker provider: build an image per release, replace the container.
	Docker *Docker `yaml:"docker,omitempty"`
	// compose provider: docker compose / podman compose stacks.
	Compose *Compose `yaml:"compose,omitempty"`
	// kubernetes provider: kubectl apply, then wait for the rollouts.
	Kubernetes *Kubernetes `yaml:"kubernetes,omitempty"`
	// helm provider: helm upgrade --install, rolled back by revision.
	Helm *Helm `yaml:"helm,omitempty"`
	// nomad provider: nomad job run with each release's job file.
	Nomad *Nomad `yaml:"nomad,omitempty"`
	// cloud_run provider: a revision per release on Google Cloud Run.
	CloudRun *CloudRun `yaml:"cloud_run,omitempty"`
	// ecs provider: a task definition per release on Amazon ECS.
	ECS *ECS `yaml:"ecs,omitempty"`
	// plugin provider: a hero-provider-<name> program on the server.
	Plugin *Plugin `yaml:"plugin,omitempty"`

	// Strategy runs the new release next to the live one and moves the
	// traffic with a reverse proxy (docker and script providers).
	Strategy *Strategy `yaml:"strategy,omitempty"`
}

// Strategy is a zero-downtime rollout. Releases take turns in two slots,
// blue and green, each listening on its own address; the proxy sends the
// traffic to the live slot. The other slot keeps the previous release
// running, so rolling back is a proxy switch.
type Strategy struct {
	Type     string   `yaml:"type,omitempty"`      // blue_green or canary
	Blue     string   `yaml:"blue,omitempty"`      // host:port the blue slot listens on
	Green    string   `yaml:"green,omitempty"`     // host:port the green slot listens on
	Steps    []int    `yaml:"steps,omitempty"`     // canary: percent of traffic to the new release, in order; default [10, 50]
	StepTime Duration `yaml:"step_time,omitempty"` // canary: how long each step is watched; default 1m
	Proxy    *Proxy   `yaml:"proxy,omitempty"`
}

// Proxy says how heroci moves the traffic.
type Proxy struct {
	Type   string `yaml:"type,omitempty"`   // caddy, nginx, haproxy or traefik
	Admin  string `yaml:"admin,omitempty"`  // caddy: admin API address; default http://127.0.0.1:2019
	ID     string `yaml:"id,omitempty"`     // caddy: the @id of your reverse_proxy handler
	File   string `yaml:"file,omitempty"`   // nginx, haproxy, traefik: the file heroci owns and rewrites
	Name   string `yaml:"name,omitempty"`   // nginx upstream, haproxy backend or traefik service name
	Check  string `yaml:"check,omitempty"`  // nginx, haproxy: tests the new file, e.g. "nginx -t"
	Reload string `yaml:"reload,omitempty"` // nginx, haproxy: loads it, e.g. "sudo systemctl reload nginx"
}

// Plugin names an outside provider: heroci runs hero-provider-<name>
// from the server's PATH, and passes With to it unchanged.
type Plugin struct {
	Name string         `yaml:"name,omitempty"`
	With map[string]any `yaml:"with,omitempty"`
}

// CloudRun holds the cloud_run provider's settings. The service must
// exist: heroci changes its image and traffic, never its other settings.
type CloudRun struct {
	Service string `yaml:"service,omitempty"` // Cloud Run service (required)
	Region  string `yaml:"region,omitempty"`  // e.g. europe-west4 (required)
	Project string `yaml:"project,omitempty"` // default: gcloud's current project
	Image   string `yaml:"image,omitempty"`   // pushed by a job, with ${HERO_SHA} in its tag (required)
}

// ECS holds the ecs provider's settings. The service must exist: heroci
// changes one container's image in its task definition, nothing else.
type ECS struct {
	Cluster   string `yaml:"cluster,omitempty"`   // ECS cluster (required)
	Service   string `yaml:"service,omitempty"`   // ECS service in it (required)
	Container string `yaml:"container,omitempty"` // which container gets the image; default: the only one
	Region    string `yaml:"region,omitempty"`    // default: the aws command's
	Image     string `yaml:"image,omitempty"`     // pushed by a job, with ${HERO_SHA} in its tag (required)
}

// Nomad holds the nomad provider's settings. ${HERO_RELEASE} and
// ${HERO_SHA} in the job file are replaced; Nomad's own ${...} stay.
// The cluster address and token come from NOMAD_ADDR and NOMAD_TOKEN
// (put the token in the deploy's secrets).
type Nomad struct {
	Job       string `yaml:"job,omitempty"`       // job file in the repository (required)
	Namespace string `yaml:"namespace,omitempty"` // default: the job's
	Region    string `yaml:"region,omitempty"`
}

// Helm holds the helm provider's settings. In set values, ${HERO_RELEASE}
// and ${HERO_SHA} are replaced; hero.release and hero.sha are always set.
type Helm struct {
	Chart     string            `yaml:"chart,omitempty"`     // folder in the repository, repo/name, or oci://...
	Version   string            `yaml:"version,omitempty"`   // chart version, for a chart from a repository
	Release   string            `yaml:"release,omitempty"`   // helm release name (required)
	Namespace string            `yaml:"namespace,omitempty"` // default: the kubeconfig's
	Context   string            `yaml:"context,omitempty"`   // kubeconfig context
	Values    []string          `yaml:"values,omitempty"`    // values files in the repository
	Set       map[string]string `yaml:"set,omitempty"`       // --set-string key=value
	Timeout   Duration          `yaml:"timeout,omitempty"`   // for the rollout; default 5m
}

// Kubernetes holds the kubernetes provider's settings. ${HERO_RELEASE}
// and ${HERO_SHA} in the manifests are replaced; nothing else is.
type Kubernetes struct {
	Manifests   []string `yaml:"manifests,omitempty"`    // YAML files or folders in the repository
	Kustomize   string   `yaml:"kustomize,omitempty"`    // or: a kustomization folder in the repository
	Namespace   string   `yaml:"namespace,omitempty"`    // default: the kubeconfig's
	Context     string   `yaml:"context,omitempty"`      // kubeconfig context; default: the current one
	Wait        []string `yaml:"wait,omitempty"`         // e.g. deployment/web; default: every Deployment, StatefulSet and DaemonSet
	WaitTimeout Duration `yaml:"wait_timeout,omitempty"` // for each rollout; default 5m
}

// Compose holds the compose provider's settings. The compose files see
// HERO_RELEASE and HERO_SHA, so images can be tagged per release
// (image: app:${HERO_RELEASE}). Each release's files are kept, so rolling
// back brings up exactly what ran before.
type Compose struct {
	Project string   `yaml:"project,omitempty"` // compose project name (required)
	Files   []string `yaml:"files,omitempty"`   // in the repository; default [compose.yaml]
}

// Docker holds the docker provider's settings. Each release is built as
// <image>:<release ID>, so rolling back runs an image that already exists.
type Docker struct {
	Name       string            `yaml:"name,omitempty"`       // container name (required)
	Image      string            `yaml:"image,omitempty"`      // image repository; default hero/<name>
	Context    string            `yaml:"context,omitempty"`    // build context in the repository; default "."
	Dockerfile string            `yaml:"dockerfile,omitempty"` // relative to the repository; default <context>/Dockerfile
	Ports      []string          `yaml:"ports,omitempty"`      // published, e.g. "127.0.0.1:8080:8080"
	Env        map[string]string `yaml:"env,omitempty"`        // container environment (secrets: use the deploy's secrets:)
	Volumes    []string          `yaml:"volumes,omitempty"`    // e.g. "/srv/data:/data"
	Network    string            `yaml:"network,omitempty"`
	Port       int               `yaml:"port,omitempty"` // with a strategy: the port the app listens on in the container
}

// SSH holds the hosts of the ssh provider. heroci uses the ssh command
// of the server's hero user, with its keys and known_hosts.
type SSH struct {
	Hosts        []string `yaml:"hosts,omitempty"`         // "user@host" or "user@host:port"
	Batch        int      `yaml:"batch,omitempty"`         // hosts switched at a time; 0: all at once
	Check        string   `yaml:"check,omitempty"`         // run on each host after its switch, until it exits 0
	CheckTimeout Duration `yaml:"check_timeout,omitempty"` // default 60s; then the deploy rolls back
}

// Script holds the commands of the script provider. Each runs with
// HERO_RELEASE (release ID) and HERO_SHA in its environment.
type Script struct {
	Prepare  string `yaml:"prepare,omitempty"`  // build/upload, no traffic change
	Activate string `yaml:"activate,omitempty"` // switch traffic to the release (required)
	Rollback string `yaml:"rollback,omitempty"` // switch back to $HERO_RELEASE (required)
}

// Health is how to tell a deploy worked. Exactly one of URL, TCP and
// Command is set.
type Health struct {
	URL       string   `yaml:"url,omitempty"`        // GET must answer 2xx
	TCP       string   `yaml:"tcp,omitempty"`        // host:port must accept connections
	Command   string   `yaml:"command,omitempty"`    // must exit 0
	Timeout   Duration `yaml:"timeout,omitempty"`    // to become healthy (default 60s)
	StableFor Duration `yaml:"stable_for,omitempty"` // must then stay healthy this long (default 10s)
	Interval  Duration `yaml:"interval,omitempty"`   // between checks (default 1s)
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

// MarshalYAML implements yaml.Marshaler. Durations print the way people
// write them: "15m" and "1h30m" rather than "15m0s" and "1h30m0s".
func (d Duration) MarshalYAML() (any, error) {
	s := time.Duration(d).String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s, nil
}
