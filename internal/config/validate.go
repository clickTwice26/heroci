package config

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Problem is one thing wrong in a pipeline file.
type Problem struct {
	Line    int          `json:"line"` // 0 when unknown
	Path    string       `json:"path"` // e.g. "jobs.build.needs"
	Message string       `json:"message"`
	Code    errcode.Code `json:"code"`
}

func (p Problem) String() string {
	if p.Line > 0 {
		return fmt.Sprintf("line %d: %s: %s", p.Line, p.Path, p.Message)
	}
	return fmt.Sprintf("%s: %s", p.Path, p.Message)
}

// InvalidError lists every problem found in a pipeline file.
type InvalidError struct {
	Problems []Problem
}

func (e *InvalidError) Error() string {
	lines := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		lines[i] = "  " + p.String()
	}
	return fmt.Sprintf("%d problem(s) in %s:\n%s", len(e.Problems), FileName, strings.Join(lines, "\n"))
}

// checker collects problems while validating.
type checker struct {
	root     *yaml.Node
	problems []Problem
}

// add records a problem at path. The path's segments are YAML keys, or
// list indexes written as "[2]".
func (c *checker) add(code errcode.Code, path []string, format string, args ...any) {
	c.problems = append(c.problems, Problem{
		Line:    lineOf(c.root, path),
		Path:    strings.Join(path, "."),
		Message: fmt.Sprintf(format, args...),
		Code:    code,
	})
}

func validate(f *File, root *yaml.Node) error {
	c := &checker{root: root}

	if f.Version != SupportedVersion {
		c.add(errcode.ConfigVersion, []string{"version"},
			"must be %d (got %d)", SupportedVersion, f.Version)
	}
	if len(f.Jobs) == 0 {
		c.add(errcode.ConfigInvalid, []string{"jobs"}, "at least one job is required")
	}
	c.checkEnv([]string{"env"}, f.Env)
	c.checkConcurrency(f.Concurrency)
	c.checkInputs(f.On.Manual)
	c.checkSchedules(f.On.Schedule)
	c.checkAfter(f.On.After)
	c.checkTriggerPaths([]string{"on", "push", "paths"}, f.On.Push)
	c.checkTriggerPaths([]string{"on", "pull_request", "paths"}, f.On.PullRequest)
	c.checkCaches([]string{"cache"}, f.Cache)
	for _, name := range JobNames(f) {
		c.checkJob(f, name)
	}
	c.checkCycles(f)
	for _, env := range DeployNames(f) {
		c.checkDeploy(f, env)
	}

	if len(c.problems) == 0 {
		return nil
	}
	return errcode.Wrap(commonCode(c.problems), &InvalidError{Problems: c.problems}, "invalid pipeline")
}

// commonCode is the code shared by all problems, or ConfigInvalid if they differ.
func commonCode(problems []Problem) errcode.Code {
	code := problems[0].Code
	for _, p := range problems[1:] {
		if p.Code != code {
			return errcode.ConfigInvalid
		}
	}
	return code
}

// lineOf returns the line of the YAML node at path, or of its closest
// existing parent, so a problem always points somewhere useful.
func lineOf(root *yaml.Node, path []string) int {
	node := root
	if node.Kind == yaml.DocumentNode && len(node.Content) > 0 {
		node = node.Content[0]
	}
	line := node.Line
	for _, segment := range path {
		node = child(node, segment)
		if node == nil {
			return line
		}
		line = node.Line
	}
	return line
}

// child returns the value under key in a mapping, or item [i] in a sequence.
func child(node *yaml.Node, segment string) *yaml.Node {
	switch node.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == segment {
				return node.Content[i+1]
			}
		}
	case yaml.SequenceNode:
		var index int
		if _, err := fmt.Sscanf(segment, "[%d]", &index); err == nil && index >= 0 && index < len(node.Content) {
			return node.Content[index]
		}
	}
	return nil
}
