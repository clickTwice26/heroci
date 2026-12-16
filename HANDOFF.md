# HANDOFF.md — where heroci stands, for the next session

Read this first, then `CLAUDE.md`/`AGENTS.md`, then `PLAN.md` §17 (roadmap).
Updated: 2026-12-16, after M7 merged (`9ae14a8 Merge #7`).

## State

| Milestone | Status |
|---|---|
| M0 Foundation · M1 Local engine · M2 Server core · M3 CLI ↔ server | merged |
| M4 Safe deploys · M5 GitHub · M6 Docs + MCP | merged (PR #6 for M6) |
| M7 Install, secrets, upgrades | merged (PR #7) |
| **M8 Parity I** | **next — not started** |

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
  (secrets E600x, backup E6101, upgrade E6201); M8 should start a new range.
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

## Next: M8 — Parity I

From PLAN §17:
- agents over mTLS, plus labels;
- services and containers;
- artifacts and cache;
- step skipping;
- concurrency groups;
- schedules and manual inputs;
- approvals (which also unlocks the MCP artifacts and approvals tools).

Design references: PLAN §4.2 (controller ↔ agents mTLS), §7 (GitHub Actions parity),
§5 (reliability rules every new state machine must follow) and `RELIABILITY.md`.

Suggested order is smallest-risk first. Each item is a few small commits:
1. step skipping;
2. concurrency groups;
3. manual inputs;
4. schedules;
5. cache;
6. artifacts;
7. services and containers;
8. approvals;
9. agents (mTLS) with labels.

## Starting prompt for a new session

> Read HANDOFF.md, CLAUDE.md and PLAN.md, then start M8 on a new branch. Commit small,
> merge the PR into main without waiting for CI, and update HANDOFF.md when you finish.
