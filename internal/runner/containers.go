package runner

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/container"
	"github.com/clickTwice26/heroci/internal/pipeline"
)

// Waits for services and for cleanup.
const (
	serviceHealthTimeout = 2 * time.Minute
	serviceHealthEvery   = time.Second
	cleanupTimeout       = time.Minute
)

// jobContainers is what a job started: a network, services and the
// container its steps run in.
type jobContainers struct {
	engine  *container.Engine
	network string
	ids     []string          // everything to remove, services first
	job     string            // container the steps run in; "": on the host
	env     map[string]string // HERO_SERVICE_* for the steps
}

// startContainers starts a job's services and container. On error, what
// was started is already removed. A job with neither returns nil.
func startContainers(ctx context.Context, job *pipeline.Job, opts Options) (*jobContainers, error) {
	if job.Container == "" && len(job.Services) == 0 {
		return nil, nil
	}
	engine := opts.Engine
	if engine == nil {
		var err error
		if engine, err = container.Detect(lookup(opts.Env), "hero"); err != nil {
			return nil, err
		}
	}
	c := &jobContainers{engine: engine, env: map[string]string{}}
	if err := c.start(ctx, job, opts); err != nil {
		c.remove(ctx, opts.Log, job.ID)
		return nil, err
	}
	return c, nil
}

func (c *jobContainers) start(ctx context.Context, job *pipeline.Job, opts Options) error {
	var err error
	if c.network, err = c.engine.CreateNetwork(ctx, safeName(job.Name)); err != nil {
		return err
	}
	for _, svc := range job.Services {
		opts.Log.Printf(job.ID, "▶ service %s (%s)", svc.Name, svc.Image)
		id, err := c.engine.StartService(ctx, container.Service{
			Name: svc.Name, Image: svc.Image, Env: svc.Env, Ports: svc.Ports, Network: c.network,
		})
		if err != nil {
			return fmt.Errorf("service %s: %w", svc.Name, err)
		}
		c.ids = append(c.ids, id)
		if err := c.describe(ctx, svc, id, job.Container != ""); err != nil {
			return fmt.Errorf("service %s: %w", svc.Name, err)
		}
		if svc.Health != "" {
			if err := c.engine.WaitHealthy(ctx, id, svc.Health, serviceHealthTimeout, serviceHealthEvery); err != nil {
				return fmt.Errorf("service %s: %w", svc.Name, err)
			}
		}
	}
	if job.Container == "" {
		return nil
	}
	opts.Log.Printf(job.ID, "▶ container %s", job.Container)
	c.job, err = c.engine.StartJob(ctx, container.Job{
		Name: safeName(job.Name), Image: job.Container, Network: c.network,
		Workspace: opts.Dir, User: currentUser(), Mounts: jobMounts(job, opts),
	})
	if err == nil {
		c.ids = append(c.ids, c.job)
	}
	return err
}

// describe sets HERO_SERVICE_<NAME>_HOST and _PORT (and _PORT_<n> for
// every port). Steps in the job container reach a service by name on its
// own ports; steps on the host reach the published ports on 127.0.0.1.
func (c *jobContainers) describe(ctx context.Context, svc pipeline.Service, id string, inContainer bool) error {
	prefix := "HERO_SERVICE_" + strings.ToUpper(strings.ReplaceAll(svc.Name, "-", "_")) + "_"
	c.env[prefix+"HOST"] = "127.0.0.1"
	if inContainer {
		c.env[prefix+"HOST"] = svc.Name
	}
	for i, port := range svc.Ports {
		value := strconv.Itoa(port)
		if !inContainer {
			var err error
			if value, err = c.engine.HostPort(ctx, id, port); err != nil {
				return err
			}
		}
		c.env[prefix+"PORT_"+strconv.Itoa(port)] = value
		if i == 0 {
			c.env[prefix+"PORT"] = value
		}
	}
	return nil
}

// remove deletes everything the job started. It runs even when the job
// was cancelled, so it does not use the job's context.
func (c *jobContainers) remove(ctx context.Context, log *Log, jobID string) {
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := c.engine.Remove(ctx, c.ids...); err != nil {
		log.Printf(jobID, "! cannot remove containers: %v", err)
	}
	if c.network != "" {
		if err := c.engine.RemoveNetwork(ctx, c.network); err != nil {
			log.Printf(jobID, "! cannot remove network %s: %v", c.network, err)
		}
	}
}

// execArgs returns the command line that runs a step in the job
// container, or nil to run it on the host. Only variables heroci and
// hero.yml set are passed in: the host's PATH and HOME would break the
// image.
func (c *jobContainers) execArgs(job *pipeline.Job, step *pipeline.Step, opts Options, dir string) []string {
	if c == nil || c.job == "" {
		return nil
	}
	base := lookup(opts.Env)
	var keys []string
	for _, kv := range stepEnv(job, step, opts) {
		key, value, _ := strings.Cut(kv, "=")
		if base(key) != value || key == "CI" || strings.HasPrefix(key, "HERO") {
			keys = append(keys, key)
		}
	}
	return c.engine.ExecArgs(c.job, dir, keys, step.Run)
}

// execEnv is the environment of the `exec` call: the step's, plus what
// the engine's command line needs to find its daemon.
func (c *jobContainers) execEnv(env []string) []string {
	if c == nil || c.job == "" {
		return env
	}
	return append(env, container.ClientEnv(os.Environ())...)
}

// lookup reads a KEY=VALUE list like os.Getenv.
func lookup(env []string) func(string) string {
	m := map[string]string{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return func(k string) string { return m[k] }
}

// safeName keeps a job name usable in container names.
func safeName(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, strings.ToLower(name))
}

// currentUser is "uid:gid", so files the steps write in the workspace
// belong to heroci; "" where there are no uids (Windows).
func currentUser() string {
	if uid := os.Getuid(); uid >= 0 {
		return strconv.Itoa(uid) + ":" + strconv.Itoa(os.Getgid())
	}
	return ""
}

// serviceEnv returns the HERO_SERVICE_* variables for stepEnv.
func (c *jobContainers) serviceEnv() map[string]string {
	if c == nil {
		return nil
	}
	return maps.Clone(c.env)
}

// jobMounts lets steps in the container write $HERO_OUTPUT, and run the
// actions the job uses.
func jobMounts(job *pipeline.Job, opts Options) []string {
	var dirs []string
	if opts.outputs != nil {
		dirs = append(dirs, opts.outputs.dir)
	}
	usesActions := slices.ContainsFunc(job.Steps, func(s pipeline.Step) bool { return s.Uses != "" })
	if usesActions && opts.ActionsDir != "" {
		// MkdirAll: the engine would create a missing folder as root.
		if err := os.MkdirAll(opts.ActionsDir, 0o750); err == nil {
			dirs = append(dirs, opts.ActionsDir)
		}
	}
	return dirs
}

// inContainer reports whether the job's steps run in a container.
func (c *jobContainers) inContainer() bool { return c != nil && c.job != "" }

// execCommand is execArgs and execEnv for an action's process: argv in
// the job's container, with env (KEY=VALUE). Nil without a container.
func (c *jobContainers) execCommand(opts Options, dir string, env, argv []string) ([]string, []string) {
	if !c.inContainer() {
		return nil, env
	}
	base := lookup(opts.Env)
	var keys []string
	for _, kv := range env {
		key, value, _ := strings.Cut(kv, "=")
		if base(key) != value || key == "CI" || strings.HasPrefix(key, "HERO") || strings.HasPrefix(key, "GITHUB_") ||
			strings.HasPrefix(key, "RUNNER_") || strings.HasPrefix(key, "INPUT_") || strings.HasPrefix(key, "STATE_") {
			keys = append(keys, key)
		}
	}
	return c.engine.ExecCommand(c.job, dir, keys, argv...), c.execEnv(env)
}
