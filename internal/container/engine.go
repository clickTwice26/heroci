package container

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// OwnerLabel marks everything heroci creates.
const OwnerLabel = "dev.heroci.owner"

// callTimeout bounds every engine call except pulls (see pullTimeout).
const (
	callTimeout = 2 * time.Minute
	pullTimeout = 20 * time.Minute
)

// Engine is the docker or podman binary.
type Engine struct {
	Bin   string // path or name of docker or podman
	Owner string // value of OwnerLabel on what this engine creates
}

// Detect finds the engine: $HERO_CONTAINER_ENGINE if set, else docker,
// else podman.
func Detect(getenv func(string) string, owner string) (*Engine, error) {
	if bin := getenv("HERO_CONTAINER_ENGINE"); bin != "" {
		return &Engine{Bin: bin, Owner: owner}, nil
	}
	for _, name := range []string{"docker", "podman"} {
		if path, err := exec.LookPath(name); err == nil {
			return &Engine{Bin: path, Owner: owner}, nil
		}
	}
	return nil, errcode.New(errcode.ContainerEngine, "neither docker nor podman is installed")
}

// run calls the engine. env holds values for "-e NAME" arguments.
func (e *Engine) run(ctx context.Context, timeout time.Duration, env map[string]string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.Bin, args...)
	cmd.Env = os.Environ()
	for _, k := range slices.Sorted(maps.Keys(env)) {
		cmd.Env = append(cmd.Env, k+"="+env[k])
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", errcode.Wrap(errcode.ContainerEngine, err, "%s %s: %s", e.Bin, args[0], strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// newName returns a unique name such as "hero-test-3fa2c1d0".
func newName(base string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "hero-" + base + "-" + hex.EncodeToString(b)
}

// envArgs turns env into "-e NAME" arguments; the values travel in the
// engine's environment.
func envArgs(env map[string]string) []string {
	var args []string
	for _, k := range slices.Sorted(maps.Keys(env)) {
		args = append(args, "-e", k)
	}
	return args
}

func (e *Engine) label() string { return OwnerLabel + "=" + e.Owner }

// CreateNetwork makes a network for one job, named after base.
func (e *Engine) CreateNetwork(ctx context.Context, base string) (string, error) {
	name := newName(base)
	_, err := e.run(ctx, callTimeout, nil, "network", "create", "--label", e.label(), name)
	return name, err
}

// RemoveNetwork deletes a network made by CreateNetwork.
func (e *Engine) RemoveNetwork(ctx context.Context, name string) error {
	_, err := e.run(ctx, callTimeout, nil, "network", "rm", name)
	return err
}

// Service is a container to start for a job.
type Service struct {
	Name    string // also its host name on the network
	Image   string
	Env     map[string]string
	Ports   []int // published on 127.0.0.1, on ports the engine picks
	Network string
}

// StartService starts svc in the background and returns its container ID.
func (e *Engine) StartService(ctx context.Context, svc Service) (string, error) {
	args := []string{"run", "--detach", "--label", e.label(), "--name", newName(svc.Name),
		"--network", svc.Network, "--network-alias", svc.Name}
	for _, p := range svc.Ports {
		args = append(args, "--publish", "127.0.0.1::"+strconv.Itoa(p))
	}
	args = append(args, envArgs(svc.Env)...)
	args = append(args, svc.Image)
	return e.run(ctx, pullTimeout, svc.Env, args...)
}

// HostPort returns the port on 127.0.0.1 that a container's port is
// published on.
func (e *Engine) HostPort(ctx context.Context, id string, port int) (string, error) {
	out, err := e.run(ctx, callTimeout, nil, "port", id, strconv.Itoa(port)+"/tcp")
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(out, "\n") // "127.0.0.1:49153"
	i := strings.LastIndex(line, ":")
	if i < 0 {
		return "", errcode.New(errcode.ContainerEngine, "unexpected port mapping %q", line)
	}
	return line[i+1:], nil
}

// WaitHealthy runs health inside the container until it exits 0, or
// timeout passes.
func (e *Engine) WaitHealthy(ctx context.Context, id, health string, timeout, every time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		_, err := e.run(ctx, callTimeout, nil, "exec", id, "sh", "-c", health)
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return errcode.Wrap(errcode.ContainerEngine, err, "not healthy after %s", timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(every):
		}
	}
}

// Job is the container a job's steps run in.
type Job struct {
	Name      string
	Image     string
	Network   string
	Workspace string   // mounted at the same path, and the working directory
	User      string   // "uid:gid", so files in the workspace stay heroci's
	Mounts    []string // more directories mounted at the same path
}

// StartJob starts the job container, idle until steps are run in it with
// ExecArgs, and returns its ID.
func (e *Engine) StartJob(ctx context.Context, j Job) (string, error) {
	args := []string{"run", "--detach", "--label", e.label(), "--name", newName(j.Name),
		"--volume", j.Workspace + ":" + j.Workspace, "--workdir", j.Workspace,
		"--env", "HOME=/tmp", "--entrypoint", "sleep"}
	for _, dir := range j.Mounts {
		args = append(args, "--volume", dir+":"+dir)
	}
	if j.Network != "" {
		args = append(args, "--network", j.Network)
	}
	if j.User != "" {
		args = append(args, "--user", j.User)
	}
	args = append(args, j.Image, "2147483647")
	return e.run(ctx, pullTimeout, nil, args...)
}

// ExecArgs is the command line that runs script in container id, in dir,
// with the variables named by envKeys taken from the caller's environment.
func (e *Engine) ExecArgs(id, dir string, envKeys []string, script string) []string {
	return e.ExecCommand(id, dir, envKeys, "sh", "-e", "-c", script)
}

// ExecCommand is the command line that runs argv in container id, as
// ExecArgs does a script.
func (e *Engine) ExecCommand(id, dir string, envKeys []string, argv ...string) []string {
	args := []string{e.Bin, "exec", "--interactive=false", "--workdir", dir}
	for _, k := range envKeys {
		args = append(args, "--env", k)
	}
	args = append(args, id)
	return append(args, argv...)
}

// ClientEnv returns the variables of heroci's own environment that tell
// the engine's command line where its daemon is (DOCKER_HOST, podman's
// XDG_RUNTIME_DIR, ...). A step's environment is cut down for safety, so
// these are added back to it for `exec`; they are not passed inside.
func ClientEnv(environ []string) []string {
	var keep []string
	for _, kv := range environ {
		if strings.HasPrefix(kv, "DOCKER_") || strings.HasPrefix(kv, "CONTAINER_") ||
			strings.HasPrefix(kv, "XDG_RUNTIME_DIR=") || strings.HasPrefix(kv, "HOME=") {
			keep = append(keep, kv)
		}
	}
	return keep
}

// Remove force-removes containers. It tries every one even if one fails.
func (e *Engine) Remove(ctx context.Context, ids ...string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := e.run(ctx, callTimeout, nil, append([]string{"rm", "--force"}, ids...)...)
	return err
}

// RemoveOwned removes every container and network this owner left behind,
// for example after a crash.
func (e *Engine) RemoveOwned(ctx context.Context) error {
	ids, err := e.run(ctx, callTimeout, nil, "ps", "--all", "--quiet", "--filter", "label="+e.label())
	if err != nil {
		return err
	}
	if ids != "" {
		if err := e.Remove(ctx, strings.Fields(ids)...); err != nil {
			return err
		}
	}
	nets, err := e.run(ctx, callTimeout, nil, "network", "ls", "--quiet", "--filter", "label="+e.label())
	if err != nil || nets == "" {
		return err
	}
	_, err = e.run(ctx, callTimeout, nil, append([]string{"network", "rm"}, strings.Fields(nets)...)...)
	return err
}

// String names the engine in log lines.
func (e *Engine) String() string { return e.Bin }

// Action is a container that runs a Docker action to its end.
type Action struct {
	Image      string
	Entrypoint string // "": the image's
	Args       []string
	Workdir    string
	Mounts     map[string]string // host folder → folder in the container
	EnvKeys    []string          // variables taken from the caller's environment
	User       string            // "uid:gid"; "": the image's user
}

// ActionArgs is the command line that runs a and removes its container
// when it ends.
func (e *Engine) ActionArgs(a Action) []string {
	args := []string{e.Bin, "run", "--rm", "--interactive=false", "--label", e.label(), "--workdir", a.Workdir}
	for _, host := range slices.Sorted(maps.Keys(a.Mounts)) {
		args = append(args, "--volume", host+":"+a.Mounts[host])
	}
	if a.User != "" {
		args = append(args, "--user", a.User)
	}
	for _, k := range slices.Sorted(slices.Values(a.EnvKeys)) {
		args = append(args, "--env", k)
	}
	if a.Entrypoint != "" {
		args = append(args, "--entrypoint", a.Entrypoint)
	}
	args = append(args, a.Image)
	return append(args, a.Args...)
}

// BuildArgs is the command line that builds dockerfile, with dir as its
// context, into an image named tag.
func (e *Engine) BuildArgs(tag, dockerfile, dir string) []string {
	return []string{e.Bin, "build", "--label", e.label(), "--tag", tag, "--file", dockerfile, dir}
}
