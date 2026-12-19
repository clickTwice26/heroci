package mcpserver

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/migrate"
)

type workflowIn struct {
	Name    string `json:"name" jsonschema:"file name, such as ci.yml"`
	Content string `json:"content" jsonschema:"the workflow's YAML"`
}

type convertIn struct {
	Workflows []workflowIn `json:"workflows,omitempty" jsonschema:"workflows to convert; default: the files in .github/workflows of the project"`
	Only      []string     `json:"only,omitempty" jsonschema:"with no workflows given: convert only these files of .github/workflows, such as ci.yml"`
}

type convertOut struct {
	YAML    string          `json:"yaml"`
	Report  *migrate.Report `json:"report"`
	Summary string          `json:"summary"`
}

// addMigrateTools offers the GitHub Actions converter. It only previews:
// writing hero.yml is left to the agent's own file tools, or to
// `hero migrate github-actions`, so the user sees the change.
func (h *handlers) addMigrateTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "convert_github_actions",
		Description: "Convert GitHub Actions workflows into a hero.yml and a report of what was converted, mapped and left " +
			"for a person (each with a docs link). Writes nothing. Finish the report's manual items before using the file.",
		Annotations: readOnly,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in convertIn) (*mcp.CallToolResult, convertOut, error) {
		workflows, err := h.workflows(in)
		if err != nil {
			return nil, convertOut{}, explain(err)
		}
		res, err := migrate.Convert(workflows)
		if err != nil {
			return nil, convertOut{}, explain(err)
		}
		r := &res.Report
		summary := fmt.Sprintf("%d converted, %d mapped, %d need a person",
			r.Count(migrate.Converted), r.Count(migrate.Mapped), r.Count(migrate.Manual))
		return nil, convertOut{YAML: string(res.YAML), Report: r, Summary: summary}, nil
	})
}

// workflows are the ones given, or those of the project.
func (h *handlers) workflows(in convertIn) ([]*migrate.Workflow, error) {
	if len(in.Workflows) == 0 {
		return migrate.LoadDir(filepath.Join(h.opts.Dir, migrate.WorkflowsDir), in.Only)
	}
	var out []*migrate.Workflow
	for _, w := range in.Workflows {
		parsed, err := migrate.Parse(w.Name, []byte(w.Content))
		if err != nil {
			return nil, errcode.Wrap(errcode.MigrateInput, err, "read workflow")
		}
		out = append(out, parsed)
	}
	return out, nil
}
