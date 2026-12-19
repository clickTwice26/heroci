package actions

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Action is an action's metadata file, action.yml, as far as heroci
// reads it.
type Action struct {
	Name    string             `yaml:"name"`
	Inputs  map[string]*Input  `yaml:"inputs"`
	Outputs map[string]*Output `yaml:"outputs"`
	Runs    Runs               `yaml:"runs"`
	Dir     string             `yaml:"-"` // the folder action.yml is in
}

// Input is one input an action takes.
type Input struct {
	Default  string `yaml:"default"`
	Required string `yaml:"required"` // "true", or an expression GitHub does not check either
}

// Output is one output. Composite actions say where its value comes from.
type Output struct {
	Value string `yaml:"value"`
}

// Runs says how the action runs.
type Runs struct {
	Using string `yaml:"using"` // composite, node20, node24, ..., docker

	Steps []*CompositeStep `yaml:"steps"` // composite

	Main   string `yaml:"main"` // node
	Pre    string `yaml:"pre"`
	Post   string `yaml:"post"`
	PreIf  string `yaml:"pre-if"`
	PostIf string `yaml:"post-if"`

	Image          string            `yaml:"image"` // docker: "Dockerfile", a path, or docker://image
	Args           []string          `yaml:"args"`
	Env            map[string]string `yaml:"env"`
	Entrypoint     string            `yaml:"entrypoint"`
	PreEntrypoint  string            `yaml:"pre-entrypoint"`
	PostEntrypoint string            `yaml:"post-entrypoint"`
}

// CompositeStep is one step of a composite action.
type CompositeStep struct {
	ID              string            `yaml:"id"`
	Name            string            `yaml:"name"`
	If              string            `yaml:"if"`
	Run             string            `yaml:"run"`
	Shell           string            `yaml:"shell"`
	Uses            string            `yaml:"uses"`
	With            map[string]string `yaml:"with"`
	Env             map[string]string `yaml:"env"`
	WorkingDir      string            `yaml:"working-directory"`
	ContinueOnError string            `yaml:"continue-on-error"`
}

// Kind is how an action runs.
type Kind string

// The kinds heroci runs.
const (
	Composite Kind = "composite"
	Node      Kind = "node"
	Docker    Kind = "docker"
)

// Kind returns how the action runs, or an error for one heroci cannot run.
func (a *Action) Kind() (Kind, error) {
	switch using := a.Runs.Using; {
	case using == "composite":
		return Composite, nil
	case using == "docker":
		return Docker, nil
	case strings.HasPrefix(using, "node") && a.Runs.Main != "":
		return Node, nil
	default:
		return "", fmt.Errorf("action %s: runs.using %q is not supported", a.Name, using)
	}
}

// Load reads action.yml (or action.yaml) in dir.
func Load(dir string) (*Action, error) {
	var data []byte
	var err error
	for _, name := range []string{"action.yml", "action.yaml"} {
		if data, err = os.ReadFile(filepath.Join(dir, name)); !errors.Is(err, fs.ErrNotExist) { //nolint:gosec // the action's own folder
			break
		}
	}
	if err != nil {
		return nil, fmt.Errorf("no action.yml in %s: %w", dir, err)
	}
	var a Action
	if err := yaml.Unmarshal(data, &a); err != nil {
		return nil, fmt.Errorf("read action.yml in %s: %w", dir, err)
	}
	a.Dir = dir
	if _, err := a.Kind(); err != nil {
		return nil, err
	}
	return &a, nil
}
