package migrate

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// Workflow is one GitHub Actions workflow file, as far as heroci reads it.
// Keys lists every key the file had, so the converter can report the ones
// it does not know instead of dropping them.
type Workflow struct {
	File        string            `yaml:"-"` // file name, e.g. ci.yml
	Name        string            `yaml:"name"`
	On          Events            `yaml:"on"`
	Env         map[string]string `yaml:"env"`
	Defaults    *Defaults         `yaml:"defaults"`
	Concurrency *Concurrency      `yaml:"concurrency"`
	Permissions Permissions       `yaml:"permissions"`
	Jobs        map[string]*Job   `yaml:"jobs"`
	JobOrder    []string          `yaml:"-"` // job IDs in file order
	Keys        []string          `yaml:"-"`
}

// Permissions is the part of permissions: heroci reads: whether the
// GitHub token may ask for OIDC ID tokens.
type Permissions struct {
	Set     bool // permissions: was written
	IDToken bool // id-token: write, or write-all
}

// UnmarshalYAML reads "write-all", "read-all" or a map of scopes.
func (p *Permissions) UnmarshalYAML(n *yaml.Node) error {
	p.Set = true
	switch n.Kind {
	case yaml.ScalarNode:
		p.IDToken = n.Value == "write-all"
	case yaml.MappingNode:
		var scopes map[string]string
		if err := n.Decode(&scopes); err != nil {
			return err
		}
		p.IDToken = scopes["id-token"] == "write"
	}
	return nil
}

// Events are the triggers of a workflow, in file order.
type Events struct {
	Order  []string
	ByName map[string]*Event
}

// Event is one trigger with its filters. Which fields are used depends
// on the event: branches for push, crons for schedule, and so on.
type Event struct {
	Branches       stringList        `yaml:"branches"`
	BranchesIgnore stringList        `yaml:"branches-ignore"`
	Tags           stringList        `yaml:"tags"`
	TagsIgnore     stringList        `yaml:"tags-ignore"`
	Paths          stringList        `yaml:"paths"`
	PathsIgnore    stringList        `yaml:"paths-ignore"`
	Types          stringList        `yaml:"types"`
	Inputs         map[string]*Input `yaml:"inputs"`    // workflow_dispatch
	Workflows      stringList        `yaml:"workflows"` // workflow_run
	Crons          []string          `yaml:"-"`         // schedule
	Keys           []string          `yaml:"-"`
}

// Input is one workflow_dispatch input.
type Input struct {
	Description string     `yaml:"description"`
	Required    string     `yaml:"required"` // "true" or "false", or an expression
	Default     string     `yaml:"default"`
	Type        string     `yaml:"type"` // string, choice, boolean, number or environment
	Options     stringList `yaml:"options"`
}

// Defaults holds `defaults.run` of a workflow or a job.
type Defaults struct {
	Run struct {
		Shell      string `yaml:"shell"`
		WorkingDir string `yaml:"working-directory"`
	} `yaml:"run"`
}

// Concurrency is written as a group name or as an object.
type Concurrency struct {
	Group            string `yaml:"group"`
	CancelInProgress string `yaml:"cancel-in-progress"` // "true", "false" or an expression
}

// Job is one job of a workflow.
type Job struct {
	Name           string                `yaml:"name"`
	Permissions    Permissions           `yaml:"permissions"`
	Needs          stringList            `yaml:"needs"`
	If             string                `yaml:"if"`
	RunsOn         RunsOn                `yaml:"runs-on"`
	Env            map[string]string     `yaml:"env"`
	Defaults       *Defaults             `yaml:"defaults"`
	TimeoutMinutes string                `yaml:"timeout-minutes"`
	ContinueOnErr  string                `yaml:"continue-on-error"`
	Strategy       *Strategy             `yaml:"strategy"`
	Container      *Container            `yaml:"container"`
	Services       map[string]*Container `yaml:"services"`
	Steps          []*Step               `yaml:"steps"`
	Uses           string                `yaml:"uses"` // a reusable workflow, instead of steps
	Outputs        map[string]string     `yaml:"outputs"`
	Keys           []string              `yaml:"-"`
}

// RunsOn is written as a label, a list of labels, or {group, labels}.
type RunsOn struct {
	Labels []string
	Group  string
}

// Strategy is a job's matrix. Matrix keeps the raw node: its values can
// be lists, include/exclude lists of objects, or one expression.
type Strategy struct {
	Matrix      yaml.Node `yaml:"matrix"`
	FailFast    string    `yaml:"fail-fast"`
	MaxParallel string    `yaml:"max-parallel"`
}

// Container is a job container or a service, written as an image name
// or as an object.
type Container struct {
	Image   string            `yaml:"image"`
	Env     map[string]string `yaml:"env"`
	Ports   stringList        `yaml:"ports"`
	Options string            `yaml:"options"`
	Keys    []string          `yaml:"-"`
}

// Step is one step: a shell command (run) or an action (uses).
type Step struct {
	ID             string            `yaml:"id"`
	Name           string            `yaml:"name"`
	If             string            `yaml:"if"`
	Uses           string            `yaml:"uses"`
	With           map[string]string `yaml:"with"`
	Run            string            `yaml:"run"`
	Shell          string            `yaml:"shell"`
	WorkingDir     string            `yaml:"working-directory"`
	Env            map[string]string `yaml:"env"`
	TimeoutMinutes string            `yaml:"timeout-minutes"`
	ContinueOnErr  string            `yaml:"continue-on-error"`
	Keys           []string          `yaml:"-"`
}

// Parse reads one workflow file. name is the file name, used in the report.
func Parse(name string, data []byte) (*Workflow, error) {
	var w Workflow
	if err := yaml.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if len(w.Jobs) == 0 {
		return nil, fmt.Errorf("%s: no jobs: is this a GitHub Actions workflow?", name)
	}
	w.File = name
	return &w, nil
}

// UnmarshalYAML records the keys and the order of the jobs.
func (w *Workflow) UnmarshalYAML(node *yaml.Node) error {
	type plain Workflow
	if err := node.Decode((*plain)(w)); err != nil {
		return err
	}
	w.Keys = mapKeys(node)
	if jobs := mapValue(node, "jobs"); jobs != nil {
		w.JobOrder = mapKeys(jobs)
	}
	return nil
}

// UnmarshalYAML accepts `on: push`, `on: [push, pull_request]` and the
// map form.
func (e *Events) UnmarshalYAML(node *yaml.Node) error {
	e.ByName = map[string]*Event{}
	switch node.Kind {
	case yaml.ScalarNode:
		e.add(node.Value, &Event{})
	case yaml.SequenceNode:
		for _, n := range node.Content {
			e.add(n.Value, &Event{})
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			ev, err := decodeEvent(node.Content[i].Value, node.Content[i+1])
			if err != nil {
				return err
			}
			e.add(node.Content[i].Value, ev)
		}
	default:
		return fmt.Errorf("line %d: on: must be an event, a list or a map", node.Line)
	}
	return nil
}

func (e *Events) add(name string, ev *Event) {
	e.Order = append(e.Order, name)
	e.ByName[name] = ev
}

// decodeEvent reads one event's settings. schedule is a list of
// {cron: ...}; every other event is a map, or empty.
func decodeEvent(name string, node *yaml.Node) (*Event, error) {
	ev := &Event{}
	switch {
	case name == "schedule":
		var crons []struct {
			Cron string `yaml:"cron"`
		}
		if err := node.Decode(&crons); err != nil {
			return nil, fmt.Errorf("on.schedule: %w", err)
		}
		for _, c := range crons {
			ev.Crons = append(ev.Crons, c.Cron)
		}
	case node.Kind == yaml.MappingNode:
		type plain Event
		if err := node.Decode((*plain)(ev)); err != nil {
			return nil, fmt.Errorf("on.%s: %w", name, err)
		}
		ev.Keys = mapKeys(node)
	}
	return ev, nil
}

// UnmarshalYAML accepts the short form, a group name.
func (c *Concurrency) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		c.Group = node.Value
		return nil
	}
	type plain Concurrency
	return node.Decode((*plain)(c))
}

// UnmarshalYAML records the keys of the job.
func (j *Job) UnmarshalYAML(node *yaml.Node) error {
	type plain Job
	if err := node.Decode((*plain)(j)); err != nil {
		return err
	}
	j.Keys = mapKeys(node)
	return nil
}

// UnmarshalYAML accepts a label, a list of labels and {group, labels}.
func (r *RunsOn) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		var v struct {
			Group  string     `yaml:"group"`
			Labels stringList `yaml:"labels"`
		}
		if err := node.Decode(&v); err != nil {
			return err
		}
		r.Group, r.Labels = v.Group, v.Labels
		return nil
	}
	var labels stringList
	if err := node.Decode(&labels); err != nil {
		return err
	}
	r.Labels = labels
	return nil
}

// UnmarshalYAML accepts the short form, an image name.
func (c *Container) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		c.Image = node.Value
		return nil
	}
	type plain Container
	if err := node.Decode((*plain)(c)); err != nil {
		return err
	}
	c.Keys = mapKeys(node)
	return nil
}

// UnmarshalYAML records the keys of the step.
func (s *Step) UnmarshalYAML(node *yaml.Node) error {
	type plain Step
	if err := node.Decode((*plain)(s)); err != nil {
		return err
	}
	s.Keys = mapKeys(node)
	return nil
}

// stringList is written as one value or as a list.
type stringList []string

// UnmarshalYAML accepts a single value.
func (l *stringList) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*l = []string{node.Value}
		return nil
	}
	var list []string
	if err := node.Decode(&list); err != nil {
		return err
	}
	*l = list
	return nil
}

// mapKeys returns the keys of a mapping node, in order.
func mapKeys(node *yaml.Node) []string {
	if node.Kind != yaml.MappingNode {
		return nil
	}
	keys := make([]string, 0, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		keys = append(keys, node.Content[i].Value)
	}
	return keys
}

// mapValue returns the value of key in a mapping node, or nil.
func mapValue(node *yaml.Node, key string) *yaml.Node {
	if node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}
