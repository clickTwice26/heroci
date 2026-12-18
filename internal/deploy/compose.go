package deploy

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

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
	err := saveRelease(p.state, r.ID, func(tmp string) error {
		for _, f := range p.files {
			if err := copyFromRepo(r.Source, f, tmp); err != nil {
				return fmt.Errorf("keep %s: %w", f, err)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	// Build from the checkout, where the build contexts are.
	return r.Source, p.compose(ctx, r, r.Source, "build")
}

func (p *composeProvider) Activate(ctx context.Context, r Release) error {
	return p.compose(ctx, r, p.dir(r.ID), "up", "--detach", "--remove-orphans")
}

func (p *composeProvider) Rollback(ctx context.Context, to Release) error {
	dir, err := savedDir(p.state, to.ID)
	if err != nil {
		return err
	}
	return p.compose(ctx, to, dir, "up", "--detach", "--remove-orphans")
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
	return cleanupSaved(p.state, p.keep, keep)
}
