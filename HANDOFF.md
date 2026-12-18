# HANDOFF.md — where heroci stands, for the next session

Read this first, then `CLAUDE.md`/`AGENTS.md`, then `PLAN.md` §17 (roadmap).
Updated: 2026-12-18, after M8 part 2 (approvals, containers).

## State

| Milestone | Status |
|---|---|
| M0 Foundation · M1 Local engine · M2 Server core · M3 CLI ↔ server | merged |
| M4 Safe deploys · M5 GitHub · M6 Docs + MCP | merged (PR #6 for M6) |
| M7 Install, secrets, upgrades | merged (PR #7) |
| **M8 Parity I** | **in progress.** Part 1 merged (PR #9): step skipping, concurrency groups, manual inputs, schedules, cache, artifacts. Part 2 (branch `feat/m8-approvals`): deploy approvals, job containers and services. Left: agents (mTLS) with labels |

`main` is clean; every check passes: `make check`, `go test ./test/e2e/ ./test/chaos/`,
and cross builds for darwin, windows, linux/arm64 and freebsd.

## How the owner wants you to work

- **Commit small** (strict): one logical change per commit, under ~300 non-test lines,
  code and its tests together, Conventional Commits. Never a whole milestone at once.
- Each commit must pass `go build ./... && go vet ./... && go test ./...` and
  `golangci-lint run ./...` (v2; `make check` runs all of it).
- One branch per milestone (`feat/m8-...`), one PR into `main`.
- **Merge the PR straight away, without waiting for GitHub CI**, then carry on
  (the owner's standing instruction). Merge with:
  ```bash
  gh pr merge N --repo clickTwice26/heroci --merge --delete-branch --subject "Merge #N: <title>"
  git checkout main && git pull --ff-only
  ```
- Push with the gh credential helper if plain `git push` asks for a password:
  ```bash
  git -c credential.helper= -c credential.helper='!gh auth git-credential' push -u origin <branch>
  ```
- End each milestone by updating: the PLAN §17 *As built* row, README status, `ARCHITECTURE.md`
  package list, and `docs/` pages for anything user-facing.

## Conventions you'll need

- Module `github.com/clickTwice26/heroci`, binary `hero` (`make build` → `./bin/hero`).
  go.mod says go 1.26.0.
- Dependencies need an ADR; the existing ones are 0001–0006. **The next free number is 0007.**
- Error codes are `HERO-Exxxx` in `internal/errcode/codes.go`. Each code gets `{Code, Title, Help}`.
  Read them with `errcode.Of(err)`; there is no `errcode.Is`. Ranges in use go up to E6xxx
  (secrets E600x, backup E6101, upgrade E6201). M8 added E1301 (run inputs), E2101 (container engine), E4007/E4008 (approvals).
- CLI commands are registered in `(a *App) commands()` in `internal/cli/cli.go`, one file per command.
  Helpers: `app.newFlags`, `parseFlags`, `addRemoteFlags` (`--server`, `--json`), `remote.connect`.
- New `hero.yml`/`server.yml` keys must also go into `internal/schema/*.schema.json` (a test checks it).
- User docs live in `docs/*.md`, embedded into the binary. The page order is set in
  `internal/handbook/handbook.go`. The CLI reference and error pages are generated, so don't edit them by hand.
- Test helpers:
  - `internal/cli`: `runCLI`, `remoteCLI`, `fakeServer`/`withHello`, `writePipeline`.
  - `internal/server`: `newAPIEnv`, `e.call`, `writeConfig`.
  - `internal/store`: `openTest`.
  - `test/e2e`: `newWorld`, `w.serve()`, which returns a `stop` func that sends SIGTERM.
- Lint gotchas:
  - gosec false positives (G304/G703) get `//nolint:gosec // reason`.
  - nolintlint rejects a nolint comment that isn't needed.
  - goimports wants the internal imports in a group of their own.

## Waiting on the owner (don't do these yourself)

- **v0.1.0 release key:** create an Ed25519 key, following "Release signing" in `docs/upgrade.md`.
  - Save the private key as the repo secret `RELEASE_SIGNING_KEY`.
  - Save the public key as the repo variable `RELEASE_PUBLIC_KEY`.
  - Then tag `v0.1.0`. Until then, `hero upgrade` works only with `--binary`.

## Known gaps carried forward (recorded in PLAN §17)

- `hero init` hasn't been built. It should also write an `AGENTS.md` into user repos.
- `mcp.toml` per-server MCP config and the `list_servers` MCP tool are not built.
- Deploy crash recovery: a rollback recovered after a crash runs **without secrets**.
- From M6: run-log MCP resources, `hero mcp install`, the `--dashboard` tab, and the heroci.dev static docs build.
- From M5: GitHub's redeliver API isn't used yet. Fork PRs are refused until the sandbox exists.

## Next: the rest of M8

Already built in part 1 (see `docs/pipeline.md`, which documents every hero.yml key):
- packages `glob` (patterns with `**`), `cron`, `archive` (safe tar.gz) and `artifacts`;
- step `inputs:`, `concurrency:`, `on.manual.inputs`, `on.schedule`, `cache:` and `artifacts:`;
- server data dirs `skip/`, `cache/` and `artifacts/`, plus the scheduler loop (`internal/server/schedules.go`);
- pull request runs use caches and skips but never save them (`runner.Options.CacheReadOnly`).

Built in part 2 (PR for `feat/m8-approvals`):
- **Approvals:** `approval: required` / `approval_timeout` on a deploy; table `approvals`
  (migration 0009), decided once, kept across retries; the worker waits in
  `internal/worker/approvals.go`; API `approvals.list` / `approvals.decide`; CLI
  `hero approvals|approve|reject`; MCP has only the read tool `list_approvals` (agents
  cannot approve, on purpose).
- **Containers and services:** package `internal/container` drives the docker or podman CLI
  (values go through the environment, never argv); `runner/containers.go` starts the
  network, services (health-waited) and job container, runs steps with `docker exec`, and
  always cleans up; the server removes leftovers at start (owner label per data dir).
  `HERO_TEST_CONTAINERS=1` runs the real-engine test.

Still to do:
1. **Agents (mTLS) with labels:** `hero agent`, and `runs_on` labels matched by the controller.
   This is the biggest piece; it deserves its own PR (part 3).

Design references: PLAN §4.2 (controller ↔ agents mTLS), §7 (GitHub Actions parity),
§5 (reliability rules every new state machine must follow) and `RELIABILITY.md`.

## Starting prompt for a new session

> Read HANDOFF.md, CLAUDE.md and PLAN.md, then continue M8 (agents next) on a new branch. Commit small,
> merge the PR into main without waiting for CI, and update HANDOFF.md when you finish.
