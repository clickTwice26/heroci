package config

import (
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
)

const deployJobs = "version: 1\njobs:\n  build:\n    steps: [{run: make}]\ndeploy:\n"

func TestDeployParses(t *testing.T) {
	f, err := Parse([]byte(deployJobs + `  production:
    needs: [build]
    when: "branch == 'main'"
    provider: release
    files: [dist/app, migrations/]
    to: /srv/myapp
    migrate: ./dist/app migrate
    restart: sudo systemctl restart myapp
    health: { url: "http://127.0.0.1:8080/healthz", stable_for: 5s }
  staging:
    provider: script
    script: { activate: ./deploy.sh, rollback: ./rollback.sh }
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := DeployNames(f); strings.Join(got, ",") != "production,staging" {
		t.Errorf("DeployNames = %v", got)
	}
	prod := f.Deploy["production"]
	if prod.To != "/srv/myapp" || len(prod.Files) != 2 || time.Duration(prod.Health.StableFor) != 5*time.Second {
		t.Errorf("production = %+v", prod)
	}
}

func TestDeployValidation(t *testing.T) {
	tests := []struct {
		name, deploy, wantMsg string
		wantCode              errcode.Code
	}{
		{"empty", "  prod:\n", "deploy is empty", errcode.ConfigInvalid},
		{"no provider", "  prod: {to: /srv/a}\n", "provider: is required", errcode.ConfigInvalid},
		{"unknown provider", "  prod: {provider: ftp}\n", `unknown provider "ftp"`, errcode.ConfigInvalid},
		{"unknown need", "  prod: {provider: script, needs: [test], script: {activate: a, rollback: b}}\n", `unknown job "test"`, errcode.UnknownJob},
		{"bad when", "  prod: {provider: script, when: 'branch ==', script: {activate: a, rollback: b}}\n", "deploy.prod.when", errcode.ExpressionSyntax},
		{"release without files", "  prod: {provider: release, to: /srv/a}\n", "needs `files:`", errcode.ConfigInvalid},
		{"release relative to", "  prod: {provider: release, files: [a], to: srv}\n", "absolute directory", errcode.ConfigInvalid},
		{"file outside repo", "  prod: {provider: release, files: [../etc/passwd], to: /srv/a}\n", "inside the repository", errcode.ConfigInvalid},
		{"absolute file", "  prod: {provider: release, files: [/etc/passwd], to: /srv/a}\n", "inside the repository", errcode.ConfigInvalid},
		{"script without rollback", "  prod: {provider: script, script: {activate: a}}\n", "script.rollback", errcode.ConfigInvalid},
		{"two health checks", "  prod: {provider: script, script: {activate: a, rollback: b}, health: {url: 'http://x', tcp: 'x:1'}}\n", "exactly one", errcode.ConfigInvalid},
		{"health url scheme", "  prod: {provider: script, script: {activate: a, rollback: b}, health: {url: 'ftp://x'}}\n", "http://", errcode.ConfigInvalid},
		{"bad env name", "  'pro d': {provider: script, script: {activate: a, rollback: b}}\n", "environment name", errcode.ConfigInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(deployJobs + tt.deploy))
			if err == nil {
				t.Fatal("expected an error")
			}
			if code, _ := errcode.Of(err); code != tt.wantCode {
				t.Errorf("code = %s, want %s (%v)", code, tt.wantCode, err)
			}
			if !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("error %q lacks %q", err, tt.wantMsg)
			}
		})
	}
}

func TestDeployApprovalRule(t *testing.T) {
	_, err := Parse([]byte("version: 1\njobs:\n  a:\n    steps: [{run: x}]\ndeploy:\n  prod:\n    provider: script\n    approval: maybe\n    script: {activate: x, rollback: y}\n"))
	if err == nil || !strings.Contains(err.Error(), `must be "required"`) {
		t.Errorf("error = %v", err)
	}
}

func TestSSHProviderRules(t *testing.T) {
	base := "version: 1\njobs:\n  a:\n    steps: [{run: x}]\ndeploy:\n  prod:\n    provider: ssh\n    files: [bin/app]\n    to: /srv/app\n"
	if _, err := Parse([]byte(base + "    ssh: {hosts: [deploy@web1.example.com, 'web2:2222'], batch: 1, check: curl -fsS localhost/health}\n")); err != nil {
		t.Fatalf("valid ssh deploy: %v", err)
	}
	for _, tt := range []struct{ yaml, want string }{
		{"", "needs `ssh.hosts`"},
		{"    ssh: {hosts: ['-oProxyCommand=evil']}\n", "is not user@host"},
		{"    ssh: {hosts: [a], batch: -1}\n", "must be positive"},
		{"    ssh: {hosts: [a]}\n    script: {activate: x, rollback: y}\n", "only the script provider"},
	} {
		_, err := Parse([]byte(base + tt.yaml))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: error %v, want %q", tt.yaml, err, tt.want)
		}
	}
}

func TestDockerProviderRules(t *testing.T) {
	base := "version: 1\njobs:\n  a:\n    steps: [{run: x}]\ndeploy:\n  prod:\n    provider: docker\n"
	if _, err := Parse([]byte(base + "    docker: {name: web, image: ghcr.io/acme/web, ports: ['127.0.0.1:8080:8080'], env: {MODE: prod}}\n")); err != nil {
		t.Fatalf("valid docker deploy: %v", err)
	}
	for _, tt := range []struct{ yaml, want string }{
		{"", "needs `docker.name`"},
		{"    docker: {name: web, image: Web}\n", "lowercase image name"},
		{"    docker: {name: web, image: 'localhost:5000/web:latest'}\n", "without a tag"},
		{"    docker: {name: web, context: ../other}\n", "inside the repository"},
		{"    docker: {name: web, volumes: ['--privileged']}\n", "may not start with '-'"},
	} {
		_, err := Parse([]byte(base + tt.yaml))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: error %v, want %q", tt.yaml, err, tt.want)
		}
	}
}

func TestComposeProviderRules(t *testing.T) {
	base := "version: 1\njobs:\n  a:\n    steps: [{run: x}]\ndeploy:\n  prod:\n    provider: compose\n"
	if _, err := Parse([]byte(base + "    compose: {project: shop, files: [deploy/compose.yaml]}\n")); err != nil {
		t.Fatalf("valid compose deploy: %v", err)
	}
	for _, tt := range []struct{ yaml, want string }{
		{"", "needs `compose.project`"},
		{"    compose: {project: Shop}\n", "needs `compose.project`"},
		{"    compose: {project: shop, files: [/etc/passwd]}\n", "inside the repository"},
	} {
		_, err := Parse([]byte(base + tt.yaml))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: error %v, want %q", tt.yaml, err, tt.want)
		}
	}
}

func TestKubernetesProviderRules(t *testing.T) {
	base := "version: 1\njobs:\n  a:\n    steps: [{run: x}]\ndeploy:\n  prod:\n    provider: kubernetes\n"
	if _, err := Parse([]byte(base + "    kubernetes: {manifests: [k8s/], namespace: shop, wait: [deployment/web]}\n")); err != nil {
		t.Fatalf("valid kubernetes deploy: %v", err)
	}
	for _, tt := range []struct{ yaml, want string }{
		{"", "either `kubernetes.manifests` or `kubernetes.kustomize`"},
		{"    kubernetes: {manifests: [a.yaml], kustomize: k}\n", "either"},
		{"    kubernetes: {kustomize: ../x}\n", "inside the repository"},
		{"    kubernetes: {kustomize: k, wait: [pod/x]}\n", "is not kind/name"},
	} {
		_, err := Parse([]byte(base + tt.yaml))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: error %v, want %q", tt.yaml, err, tt.want)
		}
	}
}

func TestHelmProviderRules(t *testing.T) {
	base := "version: 1\njobs:\n  a:\n    steps: [{run: x}]\ndeploy:\n  prod:\n    provider: helm\n"
	if _, err := Parse([]byte(base + "    helm: {chart: charts/web, release: web, values: [deploy/prod.yaml], set: {image.tag: '${HERO_RELEASE}'}}\n")); err != nil {
		t.Fatalf("valid helm deploy: %v", err)
	}
	if _, err := Parse([]byte(base + "    helm: {chart: 'oci://ghcr.io/acme/web', version: 1.2.3, release: web}\n")); err != nil {
		t.Fatalf("valid oci chart: %v", err)
	}
	for _, tt := range []struct{ yaml, want string }{
		{"", "needs `helm.chart` and `helm.release`"},
		{"    helm: {chart: c, release: Web}\n", "needs `helm.chart`"},
		{"    helm: {chart: /etc, release: web}\n", "folder in the repository"},
		{"    helm: {chart: c, release: web, set: {'a=b': x}}\n", "not a helm value key"},
		{"    helm: {chart: c, release: web, namespace: --all}\n", "may not start with '-'"},
	} {
		_, err := Parse([]byte(base + tt.yaml))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: error %v, want %q", tt.yaml, err, tt.want)
		}
	}
}

func TestNomadProviderRules(t *testing.T) {
	base := "version: 1\njobs:\n  a:\n    steps: [{run: x}]\ndeploy:\n  prod:\n    provider: nomad\n"
	if _, err := Parse([]byte(base + "    nomad: {job: deploy/web.nomad.hcl, namespace: shop}\n")); err != nil {
		t.Fatalf("valid nomad deploy: %v", err)
	}
	for _, tt := range []struct{ yaml, want string }{
		{"", "needs `nomad.job`"},
		{"    nomad: {job: ../web.hcl}\n", "inside the repository"},
		{"    nomad: {job: web.hcl, region: -x}\n", "may not start with '-'"},
	} {
		_, err := Parse([]byte(base + tt.yaml))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: error %v, want %q", tt.yaml, err, tt.want)
		}
	}
}

func TestPluginProviderRules(t *testing.T) {
	base := "version: 1\njobs:\n  a:\n    steps: [{run: x}]\ndeploy:\n  prod:\n    provider: plugin\n"
	if _, err := Parse([]byte(base + "    plugin: {name: fly, with: {app: shop, regions: [ams, fra]}}\n")); err != nil {
		t.Fatalf("valid plugin deploy: %v", err)
	}
	for _, yaml := range []string{"", "    plugin: {name: ../evil}\n", "    plugin: {name: Fly}\n"} {
		if _, err := Parse([]byte(base + yaml)); err == nil || !strings.Contains(err.Error(), "needs `plugin.name`") {
			t.Errorf("%q: error %v", yaml, err)
		}
	}
}
