package agentapi

import (
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// Paths, all under the version prefix. Task paths end in the task ID.
const (
	Prefix        = "/agent/v1/"
	JoinPath      = Prefix + "join"
	RenewPath     = Prefix + "renew"
	ClaimPath     = Prefix + "claim"
	SourcePath    = Prefix + "source/"    // + task ID; GET → tar.gz of the checkout
	LogPath       = Prefix + "log/"       // + task ID; POST log text; 410: stop the job
	ArtifactsPath = Prefix + "artifacts/" // + task ID; POST tar.gz of artifact files
	ResultPath    = Prefix + "result/"    // + task ID; POST Result
)

// Timings both sides rely on.
const (
	ClaimWait     = 25 * time.Second // the server answers a Claim within this; 204: nothing yet
	Heartbeat     = 5 * time.Second  // an agent posts the log at least this often while running a job
	LostAfter     = 60 * time.Second // a running job with no Log post for this long is lost
	CertLifetime  = 24 * time.Hour
	RenewAfter    = CertLifetime / 2
	TokenLifetime = 24 * time.Hour // a join token not used within this expires
)

// JoinRequest spends a token for a first certificate.
type JoinRequest struct {
	Token string `json:"token"` // "<name>.<secret>", from hero agents add
	CSR   string `json:"csr"`   // PEM certificate request
}

// Certificate is the answer to Join and Renew.
type Certificate struct {
	Cert    string   `json:"cert"`   // PEM
	CA      string   `json:"ca"`     // PEM; the agent trusts only this
	Labels  []string `json:"labels"` // as the server knows them
	Expires int64    `json:"expires"`
}

// RenewRequest asks for a new certificate, sent with the current one.
type RenewRequest struct {
	CSR string `json:"csr"`
}

// Task is a job given to an agent.
type Task struct {
	ID      string            `json:"id"`
	RunID   int64             `json:"run_id"`
	Repo    string            `json:"repo"`
	Job     pipeline.Job      `json:"job"`
	Event   string            `json:"event"`
	Info    workspace.Info    `json:"info"`
	Inputs  map[string]string `json:"inputs,omitempty"`
	Secrets map[string]string `json:"secrets,omitempty"` // only those the job lists
	Env     map[string]string `json:"env,omitempty"`     // runner.Options.JobEnv: how to ask for ID tokens
}

// Result is how a job ended on the agent.
type Result struct {
	Status  runner.Status     `json:"status"`
	Error   string            `json:"error,omitempty"`
	Outputs map[string]string `json:"outputs,omitempty"` // what the job wrote to $HERO_OUTPUT
}

// SplitToken returns the agent name and secret of a join token.
func SplitToken(token string) (name, secret string, ok bool) {
	name, secret, ok = strings.Cut(token, ".")
	return name, secret, ok && name != "" && secret != ""
}
