//go:build unix

package deploy

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

const k8sManifest = `apiVersion: apps/v1
kind: Deployment
metadata: { name: web }
spec:
  template:
    spec:
      containers: [{ name: web, image: "shop:${HERO_RELEASE}", env: [{ name: X, value: "$KEEP_ME" }] }]
---
apiVersion: v1
kind: Service
metadata: { name: web }
`

func k8sSetup(t *testing.T, cfg config.Kubernetes) (*kubernetesProvider, string, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "kubectl")
	script := `#!/bin/sh
echo "$*" >> ` + log + `
case "$*" in
  *kustomize*) cat "$(dirname "$0")/kustomized" ;;
  *"rollout status"*) [ -f "$(dirname "$0")/fail" ] && exit 1 ;;
esac
exit 0
`
	_ = os.WriteFile(bin, []byte(script), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "kustomized"), []byte(k8sManifest), 0o600)
	c := &config.Deploy{Provider: config.ProviderK8s, Kubernetes: &cfg}
	p := newKubernetesProvider(c, shell{out: &bytes.Buffer{}}, filepath.Join(t.TempDir(), "state"), 2)
	p.bin = bin
	src := t.TempDir()
	_ = os.MkdirAll(filepath.Join(src, "k8s"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "k8s", "web.yaml"), []byte(k8sManifest), 0o600)
	_ = os.WriteFile(filepath.Join(src, "k8s", "README.md"), []byte("not yaml"), 0o600)
	return p, src, log
}

func TestKubernetesProvider(t *testing.T) {
	ctx := context.Background()
	p, src, log := k8sSetup(t, config.Kubernetes{Manifests: []string{"k8s"}, Namespace: "shop"})
	r1 := Release{ID: "00000001-a", SHA: "a", Source: src}
	r2 := Release{ID: "00000002-b", SHA: "b", Source: src}
	for _, r := range []Release{r1, r2} {
		if _, err := p.Prepare(ctx, r); err != nil {
			t.Fatal(err)
		}
		if err := p.Activate(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	saved, _ := os.ReadFile(filepath.Join(p.state, r2.ID, manifestFile))
	if !strings.Contains(string(saved), `image: "shop:00000002-b"`) || !strings.Contains(string(saved), "$KEEP_ME") {
		t.Errorf("rendered manifest:\n%s", saved)
	}
	if strings.Contains(string(saved), "not yaml") {
		t.Error("a non-YAML file went into the manifest")
	}
	if err := p.Rollback(ctx, r1); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(log)
	calls := string(data)
	for _, want := range []string{
		"--namespace shop apply --dry-run=server --filename " + filepath.Join(p.state, r1.ID, manifestFile),
		"--namespace shop rollout status deployment/web --timeout 5m0s",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("no call %q in:\n%s", want, calls)
		}
	}
	if strings.Count(calls, "--namespace shop apply --filename "+filepath.Join(p.state, r1.ID, manifestFile)) != 2 {
		t.Errorf("rollback did not apply release 1 again:\n%s", calls)
	}
}

func TestKubernetesFailedRollout(t *testing.T) {
	ctx := context.Background()
	p, src, _ := k8sSetup(t, config.Kubernetes{Kustomize: "k8s", Wait: []string{"deployment/web"}})
	_ = os.WriteFile(filepath.Join(filepath.Dir(p.bin), "fail"), nil, 0o600)
	r := Release{ID: "00000001-a", SHA: "a", Source: src}
	if _, err := p.Prepare(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := p.Activate(ctx, r); err == nil || !strings.Contains(err.Error(), "deployment/web did not roll out") {
		t.Errorf("Activate = %v", err)
	}
}
