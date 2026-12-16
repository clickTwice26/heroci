# 0005. Use the official Go MCP SDK for `hero mcp`

- **Status:** accepted
- **Date:** 2026-12-16

## Context

`hero mcp` lets AI agents (Claude Code, Cursor, any MCP client) read heroci's docs and
operate its server. MCP is JSON-RPC with a capability handshake, tool schemas, resources
and prompts, and the protocol still evolves.

## Decision

Use `github.com/modelcontextprotocol/go-sdk`, the SDK maintained by the MCP project with the
Go team. heroci uses its stdio transport, typed tools (input schemas generated from Go
structs and validated by the SDK), resources and prompts.

## Consequences

- Protocol changes are handled by the SDK, not by us.
- The module requires several others (jsonschema-go, segmentio/encoding, x/oauth2 for its
  HTTP transport). Only `hero mcp` links it; the daemon does not use it. `govulncheck` covers it.

## Alternatives considered

- **Our own JSON-RPC server:** about 300 lines today, but every protocol revision would be
  ours to follow, and getting the handshake subtly wrong breaks clients silently.
- **A third-party SDK (mark3labs/mcp-go):** popular, but not maintained by the protocol's
  authors.
