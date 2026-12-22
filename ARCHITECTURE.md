# Architecture

This file describes the code **as it exists today**. For the full design and future work, see
[PLAN.md](PLAN.md). Keep this file updated in the same pull request that changes the structure.

## One binary

`cmd/hero` is the only entry point. It hands its arguments to `internal/cli`, which picks a
command: `validate`, `plan` and `run` use the pipeline engine locally; `serve` starts the
server daemon; `status`, `logs`, `cancel`, `rerun` and `run --remote` talk to a server over
SSH, where `rpc` carries their requests to the daemon. Later the same binary will also be
the agent and the MCP server.

## Packages (current)

```
cmd/hero            entry point: builds the CLI and exits with its code
internal/cli        commands (validate, plan, run, serve, status, logs, ...) and the router
internal/config     reads hero.yml, reports problems with line numbers
internal/expr       tiny, safe expression language used by `if:`
internal/pipeline   hero.yml → plan: matrix expansion, job selection, ordering, triggers
internal/runner     runs a plan: shell steps in process groups, timeouts, parallel jobs, logs
internal/workspace  git: facts about a checkout, bare mirrors, per-run worktrees
internal/archive    .tar.gz of workspace files for cache and artifacts; never unpacks outside
internal/artifacts  files jobs leave on the server: save, list, open, expire
internal/cron       five-field cron expressions for on.schedule, in UTC
internal/glob       path patterns with "**", and the files that match them
internal/container  docker or podman command line: job containers, services, cleanup
internal/errcode    stable error codes (HERO-Exxxx) shown to users and documented

internal/state      the run life cycle as an explicit state machine (pure, no I/O)
internal/store      SQLite: runs, audit trail, deliveries, outbox, deploys, environments; migrations
internal/github     webhooks (signature, push, pull_request), App sign-in, check runs, annotations
internal/report     delivers the outbox to GitHub as check runs, with retries
internal/notify     tells Slack, Discord, email and webhooks about failures, deploys and approvals
internal/inbox      durable on-disk inbox of webhook deliveries
internal/worker     claims queued runs and executes them, then deploys; crash recovery at startup
internal/deploy     deploy engine: providers, strategies, health checks, rollback, deploy crash recovery
internal/apps       lets the sandboxed server write one app's folder and restart its service, or move one upstream's traffic
internal/proxy      moves traffic between deploy slots: Caddy admin API, nginx/HAProxy/Traefik files
internal/systemd    sd_notify: ready, watchdog, stopping
internal/rpc        JSON-lines protocol between the CLI and hero serve
internal/server     hero serve: server.yml, webhooks, reconciliation, badges, CLI API, shutdown
internal/handbook   the embedded docs: search, safe HTML, llms.txt, the local docs web UI
internal/dashboard  read-only web pages of runs, logs and deploys, served by hero docs --dashboard
internal/view       words for times and states, shared by the CLI and the dashboard
internal/schema     JSON Schemas of hero.yml and server.yml, checked against the Go structs
internal/mcpserver  hero mcp: MCP tools for AI agents, in tiers, on top of rpc and handbook
internal/secrets    the secrets key, sealing (AES-256-GCM) and masking of secret values in logs
internal/backup     backup archives of a live server, and restore that checks before it changes
internal/doctor     health check results, and the checks that do not depend on heroci itself
internal/pki        the server's small CA: agent client certificates and its own TLS certificate
internal/agentapi   the server ↔ hero agent protocol (HTTPS with mutual TLS)
internal/agent      hero agent: join, renew, claim jobs, run them, stream logs back
internal/support    support bundles, every secret value masked
internal/upgrade    signed-release checks, atomic binary swap, rollback of binary and database
internal/migrate    GitHub Actions workflows → hero.yml, with a report of what needs a person
internal/actions    marketplace actions in steps: fetch by commit, composite/Node/Docker, GitHub's runtime
internal/oidc       OIDC issuer: signing key, discovery and JWKS, ID tokens for jobs with id_token: true
                    (shadow mode and `hero compare` live in server and cli)
contrib             files installed on servers (the systemd unit), embedded for hero connect
test/chaos          kills a real hero serve with SIGKILL and checks recovery
test/e2e            drives a real hero serve with the real CLI
```

Dependencies only point downwards:

```
cli ──▶ server ──▶ worker ──▶ runner ──▶ pipeline ──▶ config ──▶ expr
 │        │          │
 │        │          ├──▶ deploy ──▶ store, runner, config
 │        │          ├──▶ store ──▶ state
 │        │          └──▶ workspace
 │        ├──▶ report ──▶ github, store
 │        ├──▶ notify ──▶ store
 │        ├──▶ inbox, github, systemd, rpc, secrets, doctor
 ├──▶ mcpserver ──▶ handbook, schema, rpc, pipeline, doctor, migrate
 ├──▶ dashboard ──▶ server, rpc, view
 ├──▶ migrate ──▶ config, expr, pipeline
 ├──▶ backup, upgrade ──▶ store
 ├──▶ support ──▶ server, store, secrets
 └──▶ runner, pipeline, workspace, rpc
(errcode is used by all)
```

## Flow of `hero run` (local)

1. `config.Load` reads and validates `hero.yml`.
2. `pipeline.Build` expands matrices, selects jobs and their dependencies, and orders them.
3. `runner.Run` starts every job whose dependencies are done, in parallel up to a limit,
   evaluates `if:` conditions, runs steps through the shell and streams prefixed logs.
4. The CLI prints a summary and exits non-zero if any required job failed.

## Flow of a push on the server

1. `server.intake` checks the signature (before reading the body), saves the delivery to the
   `inbox` (fsync), and answers `202`.
2. It records the delivery and queues a run in one transaction (`store.AcceptDelivery`), so
   a redelivery or an inbox replay never creates a run twice, then removes the inbox file.
3. A `worker.Pool` worker claims the oldest queued run (`queued → running`, compare-and-swap),
   syncs the mirror, checks out a worktree, loads that commit's `hero.yml`, checks `on:`,
   and runs the plan with `runner.Run`, logging to a file.
4. The worker records the outcome (`success`, `failed`, `skipped`, or `interrupted` if heroci
   is stopping) and removes the worktree.
5. On every start, `worker.Recover` moves runs left `running` by a crash to `interrupted`, then
   back to `queued` or to `failed` after `max_attempts`, and removes leftover worktrees.

Every state change goes through `store.MoveRun`, which checks `state.CanMove` and writes an
audit entry and an outbox row in the same transaction. `report.Reporter` drains the outbox,
creating or updating the run's GitHub check run from the run's current state.
`server.reconciler` compares branch heads with what was built and queues missed pushes.

## Flow of a CLI command (`hero logs -f 42`)

1. `cli` runs `ssh <server> hero rpc` (or dials `unix:` directly) and sends `hello` to check
   that both sides speak the same protocol version.
2. On the server, `hero rpc` only copies bytes between SSH and `data_dir/hero.sock`.
3. `server.api` answers each request (`runs.list`, `runs.get`, `runs.logs`, `runs.cancel`,
   `runs.rerun`, `runs.trigger`). Following a log streams events until the run is final.
4. Cancelling a running run asks `worker.Pool` to cancel that run's context; the worker
   records it as `cancelled` (not `interrupted`, so recovery does not retry it).
