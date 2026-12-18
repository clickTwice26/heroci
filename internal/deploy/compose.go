package deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/container"
)

// composeProvider runs a compose stack. Prepare keeps a copy of the
// release's compose files in the environment's state folder and builds
// the images; Activate and Rollback run `up` with a release's saved
// files, so rolling back needs no checkout.
type composeProvider struct {
	project string
	files   []string // in the repository
	state   string   // releases' compose files: <state>/<release>/
	keep    int
	sh      shell
	bin     string // docker or podman; both have "compose"
}

func newComposeProvider(c *config.Deploy, sh shell, state string, keep int) *composeProvider {
	bin := "docker"
	if e, err := container.Detect(os.Getenv, ""); err == nil {
		bin = e.Bin
	}
	files := c.Compose.Files
	if len(files) == 0 {
		files = []string{"compose.yaml"}
	}
	return &composeProvider{project: c.Compose.Project, files: files, state: state, keep: keep, sh: sh, bin: bin}
}

func (p *composeProvider) dir(id string) string { return filepath.Join(p.state, id) }

func (p *composeProvider) Prepare(ctx context.Context, r Release) (string, error) {
	if p.state == "" {
		return "", errors.New("the compose provider needs the server's state folder")
	}
	if err := p.save(r); err != nil {
		return "", err
	}
	// Build from the checkout, where the build contexts are.
	return r.Source, p.compose(ctx, r, r.Source, "build")
}

// save copies the compose files into <state>/<release>, all or nothing.
func (p *composeProvider) save(r Release) error {
	dir := p.dir(r.ID)
	if _, err := os.Stat(dir); err == nil {
		return nil // saved before a crash
	}
	tmp := dir + ".partial"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	for _, f := range p.files {
		if err := copyFromRepo(r.Source, f, tmp); err != nil {
			return fmt.Errorf("keep %s: %w", f, err)
		}
	}
	return os.Rename(tmp, dir)
}

func (p *composeProvider) Activate(ctx context.Context, r Release) error {
	return p.compose(ctx, r, p.dir(r.ID), "up", "--detach", "--remove-orphans")
}

func (p *composeProvider) Rollback(ctx context.Context, to Release) error {
	if _, err := os.Stat(p.dir(to.ID)); err != nil {
		return fmt.Errorf("the compose files of release %s are gone: %w", to.ID, err)
	}
	return p.compose(ctx, to, p.dir(to.ID), "up", "--detach", "--remove-orphans")
}

// compose runs `compose <args>` on the release's saved files, with dir
// as the project directory, and HERO_RELEASE and HERO_SHA set for the
// files' ${...} variables.
func (p *composeProvider) compose(ctx context.Context, r Release, dir string, args ...string) error {
	argv := []string{p.bin, "compose", "--project-name", p.project, "--project-directory", dir}
	for _, f := range p.files {
		argv = append(argv, "--file", filepath.Join(p.dir(r.ID), f))
	}
	return p.sh.execWith(ctx, nil, dir, releaseEnv(r), append(argv, args...)...)
}

// Cleanup removes the saved files of old releases, never those in keep.
// Images are left to `docker image prune`.
func (p *composeProvider) Cleanup(_ context.Context, keep []string) error {
	entries, err := os.ReadDir(p.state)
	if err != nil {
		return err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && filepath.Ext(e.Name()) != ".partial" {
			ids = append(ids, e.Name())
		}
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	for i, id := range ids {
		if i >= p.keep && !slices.Contains(keep, id) {
			if err := os.RemoveAll(p.dir(id)); err != nil {
				return err
			}
		}
	}
	return nil
}
