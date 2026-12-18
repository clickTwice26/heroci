package deploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/clickTwice26/heroci/internal/config"
)

const (
	defaultWaitTimeout = 5 * time.Minute
	manifestFile       = "manifest.yaml"
)

// kubernetesProvider applies a release's rendered manifest and waits for
// its rollouts. The manifest is rendered once, in Prepare, and kept, so
// rolling back applies exactly what ran before.
type kubernetesProvider struct {
	cfg   config.Kubernetes
	state string
	keep  int
	sh    shell
	bin   string // kubectl
}

func newKubernetesProvider(c *config.Deploy, sh shell, state string, keep int) *kubernetesProvider {
	p := &kubernetesProvider{cfg: *c.Kubernetes, state: state, keep: keep, sh: sh, bin: "kubectl"}
	if p.cfg.WaitTimeout <= 0 {
		p.cfg.WaitTimeout = config.Duration(defaultWaitTimeout)
	}
	return p
}

// kubectl is the command line with the context and namespace.
func (p *kubernetesProvider) kubectl(args ...string) []string {
	argv := []string{p.bin}
	if p.cfg.Context != "" {
		argv = append(argv, "--context", p.cfg.Context)
	}
	if p.cfg.Namespace != "" {
		argv = append(argv, "--namespace", p.cfg.Namespace)
	}
	return append(argv, args...)
}

// Prepare renders and keeps the manifest, then has the cluster check it
// (a server-side dry run) without changing anything.
func (p *kubernetesProvider) Prepare(ctx context.Context, r Release) (string, error) {
	err := saveRelease(p.state, r.ID, func(tmp string) error {
		manifest, err := p.render(ctx, r)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(tmp, manifestFile), manifest, 0o600)
	})
	if err != nil {
		return "", err
	}
	file := filepath.Join(p.state, r.ID, manifestFile)
	return r.Source, p.sh.exec(ctx, r.Source, p.kubectl("apply", "--dry-run=server", "--filename", file)...)
}

// render builds the manifest from the repository and fills in the
// release. Only ${HERO_RELEASE} and ${HERO_SHA} are replaced, so other
// $ text in the manifests stays as written.
func (p *kubernetesProvider) render(ctx context.Context, r Release) ([]byte, error) {
	var raw []byte
	if p.cfg.Kustomize != "" {
		out, err := p.sh.output(ctx, p.kubectl("kustomize", filepath.Join(r.Source, p.cfg.Kustomize))...)
		if err != nil {
			return nil, err
		}
		raw = []byte(out)
	} else {
		var err error
		if raw, err = readManifests(r.Source, p.cfg.Manifests); err != nil {
			return nil, err
		}
	}
	fill := strings.NewReplacer("${HERO_RELEASE}", r.ID, "${HERO_SHA}", r.SHA)
	return []byte(fill.Replace(string(raw))), nil
}

// readManifests joins YAML files, and the .yaml and .yml files of
// folders in name order, into one multi-document manifest.
func readManifests(repo string, paths []string) ([]byte, error) {
	root, err := os.OpenRoot(repo) // never reads outside the repository
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	var out bytes.Buffer
	for _, p := range paths {
		err := fs.WalkDir(root.FS(), filepath.ToSlash(filepath.Clean(p)), func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if ext := filepath.Ext(name); ext != ".yaml" && ext != ".yml" {
				return nil
			}
			data, err := fs.ReadFile(root.FS(), name)
			if err != nil {
				return err
			}
			out.WriteString("---\n")
			out.Write(data)
			out.WriteString("\n")
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("manifests %s: %w", p, err)
		}
	}
	if out.Len() == 0 {
		return nil, errors.New("no .yaml or .yml files in the manifests")
	}
	return out.Bytes(), nil
}

func (p *kubernetesProvider) Activate(ctx context.Context, r Release) error {
	return p.apply(ctx, r.ID)
}

// Rollback applies the earlier release's manifest. Objects that only the
// failed release added are left in place.
func (p *kubernetesProvider) Rollback(ctx context.Context, to Release) error {
	return p.apply(ctx, to.ID)
}

// apply applies a saved manifest and waits for each rollout to finish.
func (p *kubernetesProvider) apply(ctx context.Context, id string) error {
	dir, err := savedDir(p.state, id)
	if err != nil {
		return err
	}
	file := filepath.Join(dir, manifestFile)
	if err := p.sh.exec(ctx, "", p.kubectl("apply", "--filename", file)...); err != nil {
		return err
	}
	workloads := p.cfg.Wait
	if len(workloads) == 0 {
		if workloads, err = workloadsIn(file); err != nil {
			return err
		}
	}
	timeout := time.Duration(p.cfg.WaitTimeout).String()
	for _, w := range workloads {
		if err := p.sh.exec(ctx, "", p.kubectl("rollout", "status", w, "--timeout", timeout)...); err != nil {
			return fmt.Errorf("%s did not roll out: %w", w, err)
		}
	}
	return nil
}

// workloadsIn lists the Deployments, StatefulSets and DaemonSets of a
// manifest as kind/name.
func workloadsIn(file string) ([]string, error) {
	f, err := os.Open(file) //nolint:gosec // a manifest heroci saved
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	dec := yaml.NewDecoder(f)
	var list []string
	for {
		var doc struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
		}
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return list, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		kind := strings.ToLower(doc.Kind)
		if slices.Contains([]string{"deployment", "statefulset", "daemonset"}, kind) && doc.Metadata.Name != "" {
			list = append(list, kind+"/"+doc.Metadata.Name)
		}
	}
}

// Cleanup removes the manifests of old releases, never those in keep.
func (p *kubernetesProvider) Cleanup(_ context.Context, keep []string) error {
	return cleanupSaved(p.state, p.keep, keep)
}
