// Package mcpserver is `hero mcp`: a Model Context Protocol server, on
// stdio, that lets AI agents read heroci's docs and operate its server.
//
// Safety rules:
//   - Tools are grouped in tiers. Read is the default; operate (trigger,
//     rerun, cancel) and production (freeze, unfreeze) must be allowed by
//     the user. A tool outside the allowed tiers is not even listed.
//   - Every tool that changes something takes a reason, recorded in the
//     server's audit trail with the actor "cli/mcp (<client>)", and a
//     dry_run that only says what would happen.
//   - Secrets are never readable: no tool returns server.yml or key files.
package mcpserver
