package mcpserver

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/pipeline"
)

type fileIn struct {
	File string `json:"file,omitempty" jsonschema:"path of the pipeline file inside the project; default hero.yml"`
}

type validateOut struct {
	Valid    bool             `json:"valid"`
	Jobs     []string         `json:"jobs,omitempty"`
	Problems []config.Problem `json:"problems,omitempty"`
	Error    string           `json:"error,omitempty"`
}

type planIn struct {
	File string   `json:"file,omitempty" jsonschema:"path of the pipeline file inside the project; default hero.yml"`
	Jobs []string `json:"jobs,omitempty" jsonschema:"only these jobs and what they need; default every job"`
}

func (h *handlers) addConfigTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "validate_config",
		Description: "Check hero.yml in the project. Problems come with line numbers and error codes. Run it after every edit.",
		Annotations: readOnly,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in fileIn) (*mcp.CallToolResult, validateOut, error) {
		f, err := h.load(in.File)
		if err == nil {
			return nil, validateOut{Valid: true, Jobs: config.JobNames(f)}, nil
		}
		out := validateOut{Error: err.Error()}
		if invalid, ok := errors.AsType[*config.InvalidError](err); ok {
			out.Problems = invalid.Problems
		} else if e, ok := errors.AsType[*errcode.Error](err); ok && e.Code == errcode.Usage {
			return nil, validateOut{}, err // a bad path is a bad call, not a bad file
		}
		return nil, out, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "plan_pipeline",
		Description: "Show the jobs hero.yml would run, matrix expanded, in order, with their steps. Runs nothing.",
		Annotations: readOnly,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in planIn) (*mcp.CallToolResult, *pipeline.Plan, error) {
		f, err := h.load(in.File)
		if err != nil {
			return nil, nil, explain(err)
		}
		plan, err := pipeline.Build(f, in.Jobs)
		return nil, plan, explain(err)
	})
}

// load reads a pipeline file. Only files inside the project are read: an
// agent should not use this to look around the machine.
func (h *handlers) load(file string) (*config.File, error) {
	if file == "" {
		file = "hero.yml"
	}
	if !filepath.IsLocal(file) {
		return nil, errcode.New(errcode.Usage, "%q is not a path inside the project", file)
	}
	return config.Load(filepath.Join(h.opts.Dir, file))
}
