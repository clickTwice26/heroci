package deploy

import (
	"cmp"
	"context"
	"maps"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/container"
)

// releaseLabel marks containers and images with their release.
const releaseLabel = "dev.heroci.release"

// dockerProvider builds <image>:<release> and replaces the container
// with one running it (the recreate strategy: a short gap while the new
// container starts). Rolling back runs the earlier image, which is kept.
type dockerProvider struct {
	cfg     config.Docker
	secrets []string // names: passed as "-e NAME", the value stays off the command line
	keep    int
	sh      shell
	bin     string // docker or podman
}

func newDockerProvider(c *config.Deploy, sh shell, keep int) *dockerProvider {
	bin := "docker"
	if e, err := container.Detect(os.Getenv, ""); err == nil {
		bin = e.Bin
	}
	return &dockerProvider{cfg: *c.Docker, secrets: c.Secrets, keep: keep, sh: sh, bin: bin}
}

func (p *dockerProvider) image() string {
	return cmp.Or(p.cfg.Image, "hero/"+strings.ToLower(p.cfg.Name))
}

func (p *dockerProvider) tag(id string) string { return p.image() + ":" + id }

// Prepare builds the release's image. Building again after a crash is
// harmless: the layers are cached.
func (p *dockerProvider) Prepare(ctx context.Context, r Release) (string, error) {
	context := cmp.Or(p.cfg.Context, ".")
	dockerfile := cmp.Or(p.cfg.Dockerfile, path.Join(context, "Dockerfile"))
	return r.Source, p.sh.exec(ctx, r.Source, p.bin, "build",
		"--label", releaseLabel+"="+r.ID, "--tag", p.tag(r.ID), "--file", dockerfile, context)
}

func (p *dockerProvider) Activate(ctx context.Context, r Release) error {
	return p.replace(ctx, r.ID)
}

func (p *dockerProvider) Rollback(ctx context.Context, to Release) error {
	return p.replace(ctx, to.ID)
}

// replace removes the running container and starts one from the
// release's image, with the same name.
func (p *dockerProvider) replace(ctx context.Context, id string) error {
	return p.start(ctx, id, p.cfg.Name, p.cfg.Ports)
}

// StartSlot runs a release in a slot's own container, <name>-<slot>,
// published on the slot's address. The other slot keeps running.
func (p *dockerProvider) StartSlot(ctx context.Context, r Release, s slot) error {
	return p.start(ctx, r.ID, p.cfg.Name+"-"+s.Name, []string{s.Addr + ":" + strconv.Itoa(p.cfg.Port)})
}

func (p *dockerProvider) start(ctx context.Context, id, name string, ports []string) error {
	// Fails when there is no container yet; a real problem shows up in run.
	_ = p.sh.exec(ctx, "", p.bin, "rm", "--force", name)
	return p.sh.exec(ctx, "", p.runArgs(id, name, ports)...)
}

func (p *dockerProvider) runArgs(id, name string, ports []string) []string {
	args := []string{p.bin, "run", "--detach", "--name", name, "--restart", "unless-stopped",
		"--label", releaseLabel + "=" + id}
	for _, port := range ports {
		args = append(args, "--publish", port)
	}
	for _, v := range p.cfg.Volumes {
		args = append(args, "--volume", v)
	}
	if p.cfg.Network != "" {
		args = append(args, "--network", p.cfg.Network)
	}
	for _, k := range slices.Sorted(maps.Keys(p.cfg.Env)) {
		args = append(args, "--env", k+"="+p.cfg.Env[k])
	}
	for _, name := range p.secrets {
		args = append(args, "--env", name)
	}
	return append(args, p.tag(id))
}

// Cleanup removes the images of old releases, never those in keep.
func (p *dockerProvider) Cleanup(ctx context.Context, keep []string) error {
	out, err := p.sh.output(ctx, p.bin, "images", "--format", "{{.Tag}}", p.image())
	if err != nil {
		return err
	}
	tags := slices.DeleteFunc(strings.Fields(out), func(t string) bool { return t == "<none>" })
	slices.Sort(tags)
	slices.Reverse(tags)
	var errs []string
	for i, tag := range tags {
		if i < p.keep || slices.Contains(keep, tag) {
			continue
		}
		if err := p.sh.exec(ctx, "", p.bin, "rmi", p.tag(tag)); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return &cleanupError{strings.Join(errs, "; ")}
	}
	return nil
}

type cleanupError struct{ msg string }

func (e *cleanupError) Error() string { return "remove old images: " + e.msg }
