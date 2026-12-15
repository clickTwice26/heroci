package config

import (
	"fmt"
	"time"

	"gopkg.in/yaml.v3"
)

// FileName is the pipeline file heroci looks for in a repository.
const FileName = "hero.yml"

// SupportedVersion is the only value of `version:` this binary understands.
const SupportedVersion = 1

// File is a parsed hero.yml.
type File struct {
	Version int               `yaml:"version"`
	On      Triggers          `yaml:"on"`
	Env     map[string]string `yaml:"env"`
	Jobs    map[string]*Job   `yaml:"jobs"`
}

// Triggers says which events start the pipeline on the server.
// `hero run` on a laptop ignores them and runs what you ask for.
type Triggers struct {
	Push        *BranchFilter `yaml:"push"`
	PullRequest *BranchFilter `yaml:"pull_request"`
	Tag         []string      `yaml:"tag"`      // tag name patterns, e.g. "v*"
	Schedule    []string      `yaml:"schedule"` // cron expressions
}

// BranchFilter limits a trigger to some branches and changed paths.
// Empty lists mean "any".
type BranchFilter struct {
	Branches []string `yaml:"branches"`
	Paths    []string `yaml:"paths"`
}

// Job is a group of steps that run in order in one workspace.
type Job struct {
	Needs        []string            `yaml:"needs"`
	If           string              `yaml:"if"`
	RunsOn       []string            `yaml:"runs_on"` // agent labels (used by the server)
	Env          map[string]string   `yaml:"env"`
	Matrix       map[string][]string `yaml:"matrix"`
	Timeout      Duration            `yaml:"timeout"`
	AllowFailure bool                `yaml:"allow_failure"`
	WorkingDir   string              `yaml:"working_dir"`
	Steps        []*Step             `yaml:"steps"`
}

// Step is one shell command.
type Step struct {
	Name         string            `yaml:"name"`
	Run          string            `yaml:"run"`
	If           string            `yaml:"if"`
	Env          map[string]string `yaml:"env"`
	Timeout      Duration          `yaml:"timeout"`
	AllowFailure bool              `yaml:"allow_failure"`
	WorkingDir   string            `yaml:"working_dir"`
}

// Duration is a time.Duration written as "90s", "15m" or "1h30m" in YAML.
type Duration time.Duration

// UnmarshalYAML implements yaml.Unmarshaler.
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	parsed, err := time.ParseDuration(node.Value)
	if err != nil {
		return &valueError{fmt.Sprintf("line %d: %q is not a duration (examples: 90s, 15m, 1h)", node.Line, node.Value)}
	}
	*d = Duration(parsed)
	return nil
}

// valueError is a well-formed YAML value that has the wrong content,
// as opposed to broken YAML syntax.
type valueError struct{ msg string }

func (e *valueError) Error() string { return e.msg }

// MarshalYAML implements yaml.Marshaler, so durations print as "15m0s".
func (d Duration) MarshalYAML() (any, error) {
	return time.Duration(d).String(), nil
}
