package mcpserver

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clickTwice26/heroci/internal/artifacts"
	"github.com/clickTwice26/heroci/internal/doctor"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
)

type listRunsIn struct {
	Repo  string `json:"repo,omitempty" jsonschema:"owner/name; default every repository"`
	Limit int    `json:"limit,omitempty" jsonschema:"most runs to return, newest first; default 20"`
}

type runsOut struct {
	Runs []store.Run `json:"runs"`
}

type approvalsOut struct {
	Approvals []store.Approval `json:"approvals"`
}

type artifactsOut struct {
	Artifacts []artifacts.Info `json:"artifacts"`
}

type runIn struct {
	ID int64 `json:"id" jsonschema:"the run number"`
}

type logsIn struct {
	ID      int64  `json:"id" jsonschema:"the run number"`
	Attempt int    `json:"attempt,omitempty" jsonschema:"only this attempt; default every attempt"`
	Tail    int    `json:"tail,omitempty" jsonschema:"only the last lines (after grep); default 200, 0 < tail <= 5000"`
	Grep    string `json:"grep,omitempty" jsonschema:"only lines matching this regular expression (RE2), such as 'error|FAIL'"`
}

type logsOut struct {
	Run       store.Run `json:"run"`
	Log       string    `json:"log"`
	Lines     int       `json:"lines"`     // lines returned
	Truncated bool      `json:"truncated"` // earlier lines were left out
}

type listDeploysIn struct {
	Repo  string `json:"repo,omitempty"`
	Env   string `json:"env,omitempty"`
	State string `json:"state,omitempty" jsonschema:"such as live, failed or rolled_back"`
	Limit int    `json:"limit,omitempty" jsonschema:"default 20"`
}

type deploysOut struct {
	Deploys []store.Deploy `json:"deploys"`
}

type secretNamesIn struct {
	Repo string `json:"repo,omitempty" jsonschema:"owner/name; default every repository"`
}

type doctorOut struct {
	Checks []doctor.Check `json:"checks"` // status ok, warn or fail; fix says what to do
}

type secretNamesOut struct {
	Secrets []store.SecretInfo `json:"secrets"` // names and who set them; never values
}

type envsOut struct {
	Environments []store.Environment `json:"environments"`
}

func (h *handlers) addRunTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_runs",
		Description: "List recent runs on the hero server, newest first.",
		Annotations: readOnly,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in listRunsIn) (*mcp.CallToolResult, runsOut, error) {
		var out runsOut
		err := h.call(ctx, req, "runs.list", store.RunFilter{Repo: in.Repo, Limit: in.Limit}, &out.Runs)
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_run",
		Description: "Get one run with its audit trail: every state change, who made it and why.",
		Annotations: readOnly,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in runIn) (*mcp.CallToolResult, server.RunDetail, error) {
		var out server.RunDetail
		err := h.call(ctx, req, "runs.get", server.RunID{ID: in.ID}, &out)
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_artifacts",
		Description: "List the artifacts a run kept (hero.yml's artifacts:): job, paths, size and expiry. A person downloads them with `hero artifacts <run> --job <job>`.",
		Annotations: readOnly,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in runIn) (*mcp.CallToolResult, artifactsOut, error) {
		var out artifactsOut
		err := h.call(ctx, req, "artifacts.list", server.ArtifactsParams{ID: in.ID}, &out.Artifacts)
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_approvals",
		Description: "List deploys waiting for a person's approval (hero.yml's approval: required). Agents cannot approve: ask the person to run `hero approve <run> --env <env>`.",
		Annotations: readOnly,
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, approvalsOut, error) {
		var out approvalsOut
		err := h.call(ctx, req, "approvals.list", server.ApprovalsParams{}, &out.Approvals)
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_logs",
		Description: "Read a run's log. Use grep (e.g. 'error|FAIL|panic') and tail to keep it short; a failing step's output is usually at the end.",
		Annotations: readOnly,
	}, h.getLogs)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_deploys",
		Description: "List recent deploys, newest first.",
		Annotations: readOnly,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in listDeploysIn) (*mcp.CallToolResult, deploysOut, error) {
		out := deploysOut{Deploys: []store.Deploy{}}
		err := h.call(ctx, req, "deploys.list", store.DeployFilter{Repo: in.Repo, Env: in.Env, State: in.State, Limit: in.Limit}, &out.Deploys)
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_secret_names",
		Description: "List which secrets are set on the server (names, when and by whom). Values are never readable.",
		Annotations: readOnly,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in secretNamesIn) (*mcp.CallToolResult, secretNamesOut, error) {
		out := secretNamesOut{Secrets: []store.SecretInfo{}}
		err := h.call(ctx, req, "secrets.list", server.SecretParams{Repo: in.Repo}, &out.Secrets)
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "server_doctor",
		Description: "Check the server's health: database, secrets key, disk, git, backups, GitHub. Each problem says how to fix it.",
		Annotations: readOnly,
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, doctorOut, error) {
		out := doctorOut{Checks: []doctor.Check{}}
		err := h.call(ctx, req, "doctor", nil, &out.Checks)
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_environments",
		Description: "List environments: the live and last good release, and whether deploys are frozen and why.",
		Annotations: readOnly,
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, envsOut, error) {
		out := envsOut{Environments: []store.Environment{}}
		err := h.call(ctx, req, "environments.list", nil, &out.Environments)
		return nil, out, err
	})
}

// maxLogBytes bounds how much log is read into memory for one call.
const maxLogBytes = 8 << 20

func (h *handlers) getLogs(ctx context.Context, req *mcp.CallToolRequest, in logsIn) (*mcp.CallToolResult, logsOut, error) {
	tail := in.Tail
	if tail <= 0 || tail > 5000 {
		tail = 200
	}
	var match *regexp.Regexp
	if in.Grep != "" {
		var err error
		if match, err = regexp.Compile(in.Grep); err != nil {
			return nil, logsOut{}, errcode.Wrap(errcode.Usage, err, "grep is not a regular expression")
		}
	}

	client, err := h.opts.Connect(ctx, via(req))
	if err != nil {
		return nil, logsOut{}, explain(err)
	}
	defer func() { _ = client.Close() }()

	var text strings.Builder
	var res server.LogsResult
	err = client.Stream(ctx, "runs.logs", server.LogsParams{ID: in.ID, Attempt: in.Attempt}, func(raw json.RawMessage) error {
		var ev server.LogEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			return errcode.Wrap(errcode.Protocol, err, "decode log event")
		}
		if text.Len() < maxLogBytes {
			text.WriteString(ev.Text)
		}
		return nil
	}, &res)
	if err != nil {
		return nil, logsOut{}, explain(err)
	}

	lines := strings.Split(strings.TrimSuffix(text.String(), "\n"), "\n")
	if match != nil {
		kept := lines[:0]
		for _, l := range lines {
			if match.MatchString(l) {
				kept = append(kept, l)
			}
		}
		lines = kept
	}
	out := logsOut{Run: res.Run, Truncated: len(lines) > tail || text.Len() >= maxLogBytes}
	if len(lines) > tail {
		lines = lines[len(lines)-tail:]
	}
	out.Lines = len(lines)
	out.Log = strings.Join(lines, "\n")
	return nil, out, nil
}
