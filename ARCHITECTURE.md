# Architecture

This file describes the code **as it exists today**. For the full design and future work, see
[PLAN.md](PLAN.md). Keep this file updated in the same pull request that changes the structure.

## One binary

`cmd/hero` is the only entry point. It hands its arguments to `internal/cli`, which picks a
command: `validate`, `plan` and `run` use the pipeline engine locally; `serve` starts the
server daemon. Later the same binary will also be the agent and the MCP server.

## Packages (current)

```
cmd/hero            entry point: builds the CLI and exits with its code
internal/cli        commands (validate, plan, run, serve, explain, version) and the router
internal/config     reads hero.yml, reports problems with line numbers
internal/expr       tiny, safe expression language used by `if:`
internal/pipeline   hero.yml → plan: matrix expansion, job selection, ordering, triggers
internal/runner     runs a plan: shell steps in process groups, timeouts, parallel jobs, logs
internal/workspace  git: facts about a checkout, bare mirrors, per-run worktrees
internal/errcode    stable error codes (HERO-Exxxx) shown to users and documented

internal/state      the run life cycle as an explicit state machine (pure, no I/O)
internal/store      SQLite: runs, audit trail, deliveries; embedded migrations with backup
internal/github     webhook signature check and push event parsing
internal/inbox      durable on-disk inbox of webhook deliveries
internal/worker     claims queued runs and executes them; crash recovery at startup
internal/systemd    sd_notify: ready, watchdog, stopping
internal/server     hero serve: server.yml, webhook endpoint, wiring, graceful shutdown
test/chaos          kills a real hero serve with SIGKILL and checks recovery
```

Dependencies only point downwards:

```
cli ──▶ server ──▶ worker ──▶ runner ──▶ pipeline ──▶ config ──▶ expr
 │        │          │
 │        │          ├──▶ store ──▶ state
 │        │          └──▶ workspace
 │        ├──▶ inbox, github, systemd
 └──▶ runner, pipeline, workspace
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
audit entry in the same transaction.
