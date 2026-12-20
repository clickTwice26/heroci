package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
)

const taskDefinitionFile = "task-definition"

// ecsProvider deploys to an Amazon ECS service that already exists. Each
// release is a new revision of the service's task definition that differs
// only in one container's image; heroci keeps which revision it became.
type ecsProvider struct {
	cfg   config.ECS
	state string
	keep  int
	sh    shell
	bin   string // aws
}

func newECSProvider(c *config.Deploy, sh shell, state string, keep int) *ecsProvider {
	return &ecsProvider{cfg: *c.ECS, state: state, keep: keep, sh: sh, bin: "aws"}
}

// aws is `aws ecs <args>` in the service's region.
func (p *ecsProvider) aws(args ...string) []string {
	argv := append([]string{p.bin, "ecs"}, args...)
	if p.cfg.Region != "" {
		argv = append(argv, "--region", p.cfg.Region)
	}
	return argv
}

// query runs an aws command and returns its answer as one line of text.
func (p *ecsProvider) query(ctx context.Context, query string, args ...string) (string, error) {
	out, err := p.sh.output(ctx, p.aws(append(args, "--query", query, "--output", "text")...)...)
	return strings.TrimSpace(out), err
}

// Prepare registers the release's task definition; the service does not
// use it yet. A crash before it is kept leaves an unused revision behind.
func (p *ecsProvider) Prepare(ctx context.Context, r Release) (string, error) {
	return r.Source, saveRelease(p.state, r.ID, func(tmp string) error {
		definition, err := p.definition(ctx, r)
		if err != nil {
			return err
		}
		// A file, not an argument: it may hold secrets, and arguments are
		// visible to every user of the server.
		input := filepath.Join(tmp, "input.json")
		defer func() { _ = os.Remove(input) }()
		if err := os.WriteFile(input, definition, 0o600); err != nil {
			return err
		}
		arn, err := p.query(ctx, "taskDefinition.taskDefinitionArn", "register-task-definition", "--cli-input-json", "file://"+input)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(tmp, taskDefinitionFile), []byte(arn), 0o600)
	})
}

// definition is the service's current task definition with r's image.
func (p *ecsProvider) definition(ctx context.Context, r Release) ([]byte, error) {
	current, err := p.live(ctx)
	if err != nil {
		return nil, err
	}
	out, err := p.sh.output(ctx, p.aws("describe-task-definition", "--task-definition", current,
		"--query", "taskDefinition", "--output", "json")...)
	if err != nil {
		return nil, err
	}
	return withImage([]byte(out), p.cfg.Container, releaseImage(p.cfg.Image, r))
}

// live is the task definition the service is set to run.
func (p *ecsProvider) live(ctx context.Context) (string, error) {
	arn, err := p.query(ctx, "services[0].taskDefinition", "describe-services", "--cluster", p.cfg.Cluster, "--services", p.cfg.Service)
	if err != nil {
		return "", err
	}
	if arn == "" || arn == "None" { // how the aws command prints null
		return "", fmt.Errorf("there is no ECS service %s in cluster %s; create it first", p.cfg.Service, p.cfg.Cluster)
	}
	return arn, nil
}

// answerOnly are the fields describe-task-definition answers with that
// register-task-definition refuses.
var answerOnly = []string{"taskDefinitionArn", "revision", "status", "requiresAttributes", "compatibilities",
	"registeredAt", "registeredBy", "deregisteredAt"}

// withImage returns a task definition, ready to register, with another
// image for the named container, or for its only one. Every other field
// passes through as it came, also those heroci does not know.
func withImage(definition []byte, name, image string) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(definition, &fields); err != nil {
		return nil, fmt.Errorf("read the task definition: %w", err)
	}
	for _, f := range answerOnly {
		delete(fields, f)
	}
	var containers []map[string]json.RawMessage
	if err := json.Unmarshal(fields["containerDefinitions"], &containers); err != nil {
		return nil, fmt.Errorf("read the task definition's containers: %w", err)
	}
	if name == "" && len(containers) != 1 {
		return nil, fmt.Errorf("the task definition has %d containers; say which one with ecs.container", len(containers))
	}
	found := false
	for _, c := range containers {
		var got string
		if err := json.Unmarshal(c["name"], &got); err != nil {
			return nil, fmt.Errorf("read a container's name: %w", err)
		}
		if name == "" || got == name {
			found = true
			c["image"], _ = json.Marshal(image) // a string always encodes
		}
	}
	if !found {
		return nil, fmt.Errorf("the task definition has no container %q", name)
	}
	var err error
	if fields["containerDefinitions"], err = json.Marshal(containers); err != nil {
		return nil, err
	}
	return json.Marshal(fields)
}

func (p *ecsProvider) Activate(ctx context.Context, r Release) error {
	return p.update(ctx, r.ID)
}

func (p *ecsProvider) Rollback(ctx context.Context, to Release) error {
	return p.update(ctx, to.ID)
}

// update sets the service to a release's task definition and waits until
// its tasks run and the old ones are gone.
func (p *ecsProvider) update(ctx context.Context, id string) error {
	dir, err := savedDir(p.state, id)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, taskDefinitionFile)) //nolint:gosec // a file heroci wrote
	if err != nil {
		return err
	}
	want := string(data)
	if err := p.sh.exec(ctx, "", p.aws("update-service", "--cluster", p.cfg.Cluster, "--service", p.cfg.Service,
		"--task-definition", want, "--query", "service.taskDefinition", "--output", "text")...); err != nil {
		return err
	}
	if err := p.sh.exec(ctx, "", p.aws("wait", "services-stable", "--cluster", p.cfg.Cluster, "--services", p.cfg.Service)...); err != nil {
		return err
	}
	// With its deployment circuit breaker on, ECS goes back to the old
	// tasks by itself, and that is stable too.
	got, err := p.live(ctx)
	if err != nil {
		return err
	}
	if got != want {
		return errors.New("ECS stopped the rollout and went back to " + got)
	}
	return nil
}

// Cleanup forgets old releases. Their task definitions stay in ECS, where
// they cost nothing.
func (p *ecsProvider) Cleanup(_ context.Context, keep []string) error {
	return cleanupSaved(p.state, p.keep, keep)
}
