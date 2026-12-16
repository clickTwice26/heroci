package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
)

type changeRunIn struct {
	ID     int64  `json:"id" jsonschema:"the run number"`
	Reason string `json:"reason" jsonschema:"why, in a few words; recorded in the audit trail"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"only say what would happen"`
}

type triggerIn struct {
	Repo   string            `json:"repo" jsonschema:"owner/name, as in server.yml"`
	Branch string            `json:"branch" jsonschema:"runs the commit this branch points to now"`
	Reason string            `json:"reason" jsonschema:"why, in a few words; recorded in the audit trail"`
	Inputs map[string]string `json:"inputs,omitempty" jsonschema:"values for hero.yml's on.manual.inputs, by name"`
	DryRun bool              `json:"dry_run,omitempty" jsonschema:"only say what would happen"`
}

type envIn struct {
	Repo   string `json:"repo" jsonschema:"owner/name, as in server.yml"`
	Env    string `json:"env" jsonschema:"environment name, as in hero.yml deploy:"`
	Reason string `json:"reason" jsonschema:"why, in a few words; shown with the environment"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"only say what would happen"`
}

// changeOut is the answer of a tool that changes something.
type changeOut struct {
	DryRun      bool               `json:"dry_run"`
	WouldDo     string             `json:"would_do,omitempty"` // dry runs only
	Run         *store.Run         `json:"run,omitempty"`
	Environment *store.Environment `json:"environment,omitempty"`
}

// changes may be done again without harm; cancel and freeze are not
// destructive (nothing is lost), so destructiveHint is false.
var changes = &mcp.ToolAnnotations{DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(false)}

func (h *handlers) addOperateTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "trigger_run",
		Description: "Queue a run of a branch's current commit on the hero server. It runs hero.yml's jobs and, if they pass, its deploys.",
		Annotations: changes,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in triggerIn) (*mcp.CallToolResult, changeOut, error) {
		if err := needReason(in.Reason); err != nil {
			return nil, changeOut{}, err
		}
		if in.DryRun {
			return nil, changeOut{DryRun: true, WouldDo: fmt.Sprintf("queue a run of %s at the commit %s points to now, then deploy as hero.yml says", in.Repo, in.Branch)}, nil
		}
		var run store.Run
		err := h.call(ctx, req, "runs.trigger", server.TriggerParams{Repo: in.Repo, Branch: in.Branch, Reason: in.Reason, Inputs: in.Inputs}, &run)
		return nil, changeOut{Run: &run}, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "rerun",
		Description: "Queue a new run of the same commit as an earlier run.",
		Annotations: changes,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in changeRunIn) (*mcp.CallToolResult, changeOut, error) {
		return h.changeRun(ctx, req, "runs.rerun", in, "queue a new run of the same commit as run %d (%s %s)")
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "cancel_run",
		Description: "Cancel a queued or running run. A running deploy is rolled back.",
		Annotations: changes,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in changeRunIn) (*mcp.CallToolResult, changeOut, error) {
		return h.changeRun(ctx, req, "runs.cancel", in, "cancel run %d (%s %s)")
	})
}

func (h *handlers) changeRun(ctx context.Context, req *mcp.CallToolRequest, method string, in changeRunIn, wouldDo string) (*mcp.CallToolResult, changeOut, error) {
	if err := needReason(in.Reason); err != nil {
		return nil, changeOut{}, err
	}
	if in.DryRun {
		var d server.RunDetail // look it up, so a dry run catches a wrong id
		if err := h.call(ctx, req, "runs.get", server.RunID{ID: in.ID}, &d); err != nil {
			return nil, changeOut{}, err
		}
		return nil, changeOut{DryRun: true, Run: &d.Run, WouldDo: fmt.Sprintf(wouldDo, d.Run.ID, d.Run.Repo, d.Run.State)}, nil
	}
	var run store.Run
	err := h.call(ctx, req, method, server.RunID{ID: in.ID, Reason: in.Reason}, &run)
	return nil, changeOut{Run: &run}, err
}

func (h *handlers) addProductionTools(s *mcp.Server) {
	for _, t := range []struct{ name, method, desc, would string }{
		{"freeze_environment", "environments.freeze", "Stop all deploys to an environment until it is unfrozen.", "freeze %s %s: no deploys until unfrozen"},
		{"unfreeze_environment", "environments.unfreeze", "Allow deploys to an environment again, and reset its failure count.", "unfreeze %s %s: deploys resume with the next run"},
	} {
		mcp.AddTool(s, &mcp.Tool{Name: t.name, Description: t.desc, Annotations: changes},
			func(ctx context.Context, req *mcp.CallToolRequest, in envIn) (*mcp.CallToolResult, changeOut, error) {
				if err := needReason(in.Reason); err != nil {
					return nil, changeOut{}, err
				}
				if in.DryRun {
					return nil, changeOut{DryRun: true, WouldDo: fmt.Sprintf(t.would, in.Repo, in.Env)}, nil
				}
				var env store.Environment
				err := h.call(ctx, req, t.method, server.EnvParams{Repo: in.Repo, Env: in.Env, Reason: in.Reason}, &env)
				return nil, changeOut{Environment: &env}, err
			})
	}
}

// needReason makes agents say why: the audit trail is only useful if it
// explains changes nobody typed by hand.
func needReason(reason string) error {
	if strings.TrimSpace(reason) == "" {
		return errcode.New(errcode.Usage, "reason is required: say in a few words why, for the audit trail")
	}
	return nil
}
