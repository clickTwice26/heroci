// Package agentapi is the protocol between the server and hero agents:
// HTTPS with mutual TLS, on the address server.yml's agents.listen gives.
//
// Agents connect out to the server, so they work behind NAT. An agent
// long-polls Claim for a job whose runs_on its labels match, downloads the
// checkout (Source), streams the log (Log, which doubles as a heartbeat
// and tells the agent when the job was cancelled), uploads the artifact
// files (Artifacts) and reports how the job ended (Result).
//
// Join is the only request without a client certificate: it spends the
// one-time token from `hero agents add` and returns the agent's first
// certificate. Renew replaces a certificate before it expires.
package agentapi
