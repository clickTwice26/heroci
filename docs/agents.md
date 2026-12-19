# AI agents: MCP, llms.txt and schemas

heroci is built so an AI coding agent (Claude Code, Cursor, VS Code, any MCP client) can
set it up, check pipelines and debug failed runs by itself, from your computer, with the
docs of the exact version you installed.

## Connect an agent with MCP

`hero mcp` is an MCP server on stdin and stdout. Your agent starts it; you don't.
Without `--server` it offers the docs and config tools; with it, the agent can also read
runs, logs and deploys through the same SSH connection the CLI uses.

**Claude Code:**

```bash
claude mcp add heroci -- hero mcp --server hero@ci.example.com
```

**Cursor** (`.cursor/mcp.json`) and **Claude Code** project scope (`.mcp.json`):

```json
{
  "mcpServers": {
    "heroci": { "command": "hero", "args": ["mcp", "--server", "hero@ci.example.com"] }
  }
}
```

**VS Code** (`.vscode/mcp.json`):

```json
{
  "servers": {
    "heroci": { "type": "stdio", "command": "hero", "args": ["mcp", "--server", "hero@ci.example.com"] }
  }
}
```

`HERO_SERVER` works in place of `--server`. The agent's SSH login is yours: whatever your
key may do on the server, the agent may ask for, limited by the tier below.

## Tiers: what the agent may do

| `--tier` | Tools |
|---|---|
| `read` (default) | `search_docs`, `get_doc`, `explain_error`, `get_schema`, `validate_config`, `plan_pipeline`, `convert_github_actions` (a preview: it writes nothing); with a server: `list_runs`, `get_run`, `get_logs`, `list_deploys`, `list_environments`, `list_secret_names`, `list_artifacts`, `list_approvals`, `server_doctor`, `compare_with_github_actions` |
| `operate` | + `trigger_run`, `rerun`, `cancel_run` |
| `production` | + `freeze_environment`, `unfreeze_environment` |

Tools above the allowed tier are not even listed, so the agent cannot try them.

Every tool that changes something:

- needs a **reason**, recorded in the run's audit trail;
- takes **`dry_run`**, which only says what would happen;
- is recorded with the actor **`cli/mcp (<client>)`**, such as `cli/mcp (claude-code)`.
  `hero status <run>` shows it.

The agent never sees secrets: no tool reads `server.yml` or key files, and the config tools
only read files inside the project.

## What the agent gets

**Tools** are listed above. `get_logs` takes `grep` (a regular expression) and `tail`, so an
agent reads the failing lines, not the whole log. Errors come back with their code
(`HERO-Exxxx`) and how to fix them.

**Resources:** every docs page (`heroci://docs/<page>`) and both JSON Schemas
(`heroci://schema/hero`, `heroci://schema/server`).

**Prompts:** `debug_run` — "find out why run N failed and propose a fix"; `migrate_github_actions` — "move this repository from GitHub Actions to heroci" (see [Migrating from GitHub Actions](migrate.md)).

## Without MCP

Everything is also reachable as plain text and JSON:

| Need | Command |
|---|---|
| Docs in a browser (offline) | `hero docs` |
| Docs for an agent | `http://127.0.0.1:7777/llms.txt` and `/llms-full.txt` while `hero docs` runs |
| One page as Markdown | `hero docs --print deploy` |
| Search | `hero docs --search "rollback" --json` |
| JSON Schema of hero.yml | `hero schema hero` |
| An error code | `hero explain --json HERO-E1003` |
| Runs, logs, deploys | every command takes `--json` |

For editors, point yaml-language-server at the schema:

```bash
hero schema hero > .hero.schema.json
```

```yaml
# yaml-language-server: $schema=.hero.schema.json
version: 1
```
