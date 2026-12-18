// Package agent is `hero agent`: a machine that runs jobs for a heroci
// server, matched by labels (runs_on). It connects out to the server over
// mutual TLS (package agentapi), so it needs no open port.
//
// Its identity lives in one directory: the private key (never sent), the
// current certificate, the server's CA and agent.json. The certificate is
// short-lived and renewed while the agent runs.
package agent
