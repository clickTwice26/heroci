# HANDOFF.md: where heroci stands, for the next session

Updated 2026-12-19, after M9 (all backends). Written so that a session with **no memory of
earlier work** (a new Claude account, a new machine) can continue exactly from here.

Read in this order: this file → `CLAUDE.md` (rules, short) → `PLAN.md` (design and roadmap;
§17 is the milestone table with *As built* rows) → `STYLE.md` before writing code →
`RELIABILITY.md` before touching persisted state.

## What heroci is

A self-hosted CI/CD and deploy tool in Go that replaces GitHub Actions. One binary, `hero`:
- `hero serve` runs on the owner's server. It takes GitHub webhooks, runs `hero.yml`
  pipelines, and deploys with automatic rollback.
- `hero` on a developer machine controls the server over SSH.
- `hero agent` runs jobs on other machines.
- There are user docs, a docs web UI and an MCP server for AI agents.

Repo: https://github.com/clickTwice26/heroci, owner's checkout `/home/dark/Desktop/heroci`.

## Exact state right now

- `main` holds the merge of this handoff; the last code change is `87ca862` ("Merge #13: M9
  part 2…"). The working tree is clean. There are no
  open PRs, no tags and no releases. Old local `feat/*` branches are all merged and can be
  deleted; the remote has only `main`.
- **M0–M9 are all merged**: PRs #1–#13 (M8 in #9, #10 and #11; M9 in #12 and #13).
- **Next milestone: M10, Migration** (see "What to do next").
- Locally, everything passes on Linux: `make check` (fmt, vet, golangci-lint, `go test -race ./...`),
  the e2e and chaos tests, and cross builds for windows, darwin, freebsd and linux/arm64.

### GitHub CI: the macOS job is red. Fix this first.

The `ci` workflow (`.github/workflows/ci.yml`) has four jobs:
- lint, vulncheck and test (ubuntu-latest) **pass**;
- **test (macos-latest) fails**.

PRs were merged anyway, on the owner's standing instruction (see "How the owner wants you to
work"). The failures on run 50263945718 are test-environment problems, not product bugs:

1. **Unix socket path too long on macOS.** macOS limits socket paths to 104 bytes, and
   `t.TempDir()` under `/var/folders/...` goes over it.
   - Affected: `internal/cli` `TestLogsFollowExitCode/cancelled` (`logs_test.go:76`:
     `listen unix …/hero.sock: bind: invalid argument`), and probably `test/e2e`
     `TestSecretsReachTheRunMasked` ("hero serve did not become ready").
   - Fix: create the socket folder with a short path (`os.MkdirTemp("/tmp", "hero")`) in
     those helpers.
2. **The ssh provider's remote scripts use GNU-only commands.**
   - `internal/deploy/ssh.go` uses `mv -T`, `xargs -r` and `ls | grep`. The fake ssh test
     runs them on the macOS runner itself, so BSD `mv` exits 64.
   - The docs say target hosts must be Linux, so either skip `ssh_test.go` on darwin
     (`//go:build linux`) or make the scripts portable. Portable is better: replace `mv -T`
     with `mv -f current.next current` on a symlink made with `ln -sfn`, which is atomic on
     both systems; check before relying on it.

Check with `gh run list --repo clickTwice26/heroci --limit 5` and
`gh run view <id> --log-failed`.

### Waiting on the owner (don't do these yourself)

- **v0.1.0 release key**: no repo secrets or variables are set yet.
  - The owner creates an Ed25519 key (see "Release signing" in `docs/upgrade.md`).
  - The private key goes in the secret `RELEASE_SIGNING_KEY`, the public key in the
    variable `RELEASE_PUBLIC_KEY`.
  - Then tag `v0.1.0` (`.github/workflows/release.yml` builds and signs it).
  - Until then, `hero upgrade` works only with `--binary`.

## How the owner wants you to work (standing instructions)

These were agreed in earlier sessions. A new account doesn't remember them, so they're here:

- **Commit small (strict).**
  - One logical change per commit, describable in one sentence, under ~300 non-test lines.
  - Code and its tests go in the same commit. Never commit a whole milestone at once.
  - Conventional Commits: `feat(deploy): …`, `fix(…)`, `docs: …`, `test(…)`, `refactor(…)`.
- **Every commit passes** `go build ./... && go vet ./... && go test ./...` and
  `golangci-lint run ./...`. `make check` runs all of it.
  - Watch out: `cmd | tail` hides a failing exit code; check `$?`.
- **Branch and PR per milestone** (for example `feat/m10-migrate`), or per part of a big
  milestone. Before opening the PR:
  - run `make check`;
  - run the cross builds (`GOOS=windows go build ./...`, `GOOS=darwin go vet ./...`,
    `GOOS=freebsd go build ./...`, `GOARCH=arm64 go build ./...`);
  - run `go test -race -count=1 ./test/... ./internal/deploy/ ./internal/server/` three
    times in a row.
- **Merge the PR right away, without waiting for GitHub CI, then carry on with the next
  work.** Don't ask whether to merge. Do tell the owner if CI is red.
  ```bash
  gh pr merge N --repo clickTwice26/heroci --merge --delete-branch --subject "Merge #N: <title>"
  git checkout main && git pull --ff-only
  ```
- If plain `git push` asks for a password, push through gh:
  ```bash
  git -c credential.helper= -c credential.helper='!gh auth git-credential' push -u origin <branch>
  ```
- **End each milestone** by updating:
  - the PLAN §17 *As built* row;
  - the README status line;
  - the package list in `ARCHITECTURE.md`;
  - the `docs/` pages for anything user-facing;
  - this file.
- Code style is strict, because it's open source:
  - readable over clever; short functions; `doc.go` per package; comments explain *why*;
  - standard library first; no global state; `context.Context` first on blocking calls;
  - wrap errors with context; user-facing errors carry an `errcode`.

## Environment facts

- go.mod says `go 1.26.0`. The owner's machine has Go 1.27.4 and golangci-lint 2.14.0 (v2 config).
- `gh` is logged in as the repo owner. Git commits use the owner's name.
- The Docker daemon is **not running** on the owner's machine. The real-engine container
  test is opt-in (`HERO_TEST_CONTAINERS=1`), and every deploy-provider test uses fake
  programs (`ssh`, `docker`, `kubectl`, `helm`, `nomad`, `hero-provider-*`) written into a
  temp dir.

## Conventions you'll need

- Module `github.com/clickTwice26/heroci`, binary `hero` (`make build` → `./bin/hero`).
- **Dependencies** need an ADR in `docs/adr/`. The existing ones are 0001–0006 (yaml,
  sqlite, server config, markdown, MCP SDK, secrets cipher). **The next free number is 0007.**
- **Error codes** are `HERO-Exxxx` in `internal/errcode/codes.go`.
  - The table must stay sorted by code. Each entry is `{Code, Title, Help}`.
  - Read them with `errcode.Of(err)`, which returns `(Code, bool)`. There is no `errcode.Is`.
    The usage error is `errcode.Usage` (E0001).
  - Highest codes in use: E1301 (inputs), E2101/E2102 (containers, no runner),
    E4007/E4008 (approvals), E5002, E6001/E6002 (secrets), E6101 (backup), E6201 (upgrade).
- **Store migrations**: `internal/store/migrations/NNNN_name.sql`. The last is
  `0010_agents.sql`, so the next is 0011. They are forward-only, one transaction each.
- **CLI**: commands are registered in `(a *App) commands()` in `internal/cli/cli.go`, one
  file per command. Helpers: `app.newFlags`, `parseFlags`, `addRemoteFlags`
  (`--server`, `--json`), `remote.connect`.
- **Config**: every new `hero.yml` or `server.yml` key also goes into
  `internal/schema/*.schema.json`; a test checks it, including inside `oneOf`. Validation
  lives in `internal/config`:
  - `deploy.go`: deploy and provider checks;
  - `providers.go`: helm, nomad and plugin;
  - `strategy.go`: blue_green, canary and proxy;
  - `rules.go`: shared checks.
- **Docs**: `docs/*.md` are embedded into the binary. Page order is set in
  `internal/handbook/handbook.go`. The CLI reference and error pages are generated; don't
  edit them by hand.
- **Test helpers**:
  - `internal/cli`: `runCLI`, `remoteCLI`, `fakeServer`/`withHello`, `writePipeline`.
  - `internal/server`: `newAPIEnv`, `e.call`, `writeConfig`.
  - `internal/store`: `openTest`.
  - `internal/deploy`: `newEngineEnv`, `e.deploy(content, healthy, edit)`, `repoWith`.
  - `test/e2e`: `newWorld`, `w.serve()`, which returns a `stop` func that sends SIGTERM.
- **Lint gotchas**:
  - gosec false positives (G304/G703) get `//nolint:gosec // reason`.
  - nolintlint rejects a nolint comment that isn't needed.
  - goimports wants internal imports in their own group.
  - `unused` and `unparam` fire on code no caller uses yet, so land helpers together with
    their first user.

## Deploy engine (M4 + M9), the part most recently built

- `internal/deploy/job.go` runs prepare → migrate → activate → verify (health) → cleanup.
  Each step is journaled first. A failure after activate rolls back to the environment's
  `LastGoodRelease`. `recover.go` finishes a journaled deploy after a crash, rebuilding the
  provider from the stored config JSON.
- Provider interface: `Prepare(ctx, Release) (dir, error)`, `Activate`,
  `Rollback(ctx, to Release)` and `Cleanup(ctx, keep []string)`. Every method must be safe to
  run twice. One file per provider in `internal/deploy/`, built in `newBaseProvider`
  (`engine.go`):
  - `release`
  - `script`
  - `ssh`
  - `docker`
  - `compose`
  - `kubernetes`
  - `helm`
  - `nomad`
  - `plugin`
- Providers that can't roll back from what is live keep each release's files under
  `<data_dir>/deploys/<repo>/<env>/<release>/` with `saveRelease`/`savedDir`/`cleanupSaved`
  (`saved.go`): compose files, kubernetes manifests, nomad job files and helm revision
  numbers.
- **Plugins**: `hero-provider-<name> <call>` with a JSON request on stdin, protocol 1
  (`plugin.go`). The protocol is documented in `docs/deploy.md`.
- **Strategies** (`strategy.go`): `blue_green` and `canary` wrap any provider with
  `StartSlot` (docker, script).
  - The new release starts in the idle slot, and the health check is aimed at it with
    `${HERO_UPSTREAM}`.
  - Then `internal/proxy` moves the traffic: Caddy through its admin API, or a file for
    nginx, HAProxy or Traefik, restored on failure.
  - The slot state is `slots.json` in the environment's state folder.
- Providers only run argv commands; values from `hero.yml` are never put into a shell
  string. ssh's remote scripts quote with `quote()`.

## What to do next

1. **Fix the macOS CI job** (above). It's small: a few commits on a `fix/macos-ci` branch.
2. **Start M10, Migration** (PLAN §9.1 and the M10 row in §17). M10 ends with **v1.0.0**,
   when the stability and support promises start. The pieces:
   - `hero migrate github-actions`: read `.github/workflows/*.yml` and write `hero.yml`.
     Print a report of what was converted 1:1, what was mapped (with why) and what needs
     manual work, with a docs link for each. Nothing is silently dropped. Reuse
     `internal/config` types for the output, and check them with the schema.
   - **Shadow mode**: run heroci next to GitHub Actions on the same commits without
     deploying. `hero compare` shows both results side by side.
   - **Migration guides** in `docs/`, with examples for common workflows.
   - The MCP tool `convert_github_actions` (PLAN mentions it for M10).
3. After M10: M11 Parity II (marketplace actions, OIDC, `workflow_run`, Windows agents),
   M12 cloud providers, M13 visibility.

## Known gaps carried forward (also in PLAN §17 *As built* rows)

- `hero init` hasn't been built. It should also write an `AGENTS.md` into user repos.
- Per-server `mcp.toml` and the `list_servers` MCP tool are not built. Also from M6:
  run-log MCP resources, `hero mcp install`, the `--dashboard` tab, and the static docs
  build for heroci.dev.
- From M5: GitHub's redeliver API isn't used yet. Fork PRs are refused until the sandbox
  exists.
- A deploy rollback recovered after a crash runs **without secrets**.
- From M8: agent tasks don't survive a server restart (the run is retried); agents use no
  cache and no step skipping; one job per agent at a time.
- From M9:
  - Saved deploy files (`<data_dir>/deploys/`) are not in backups.
  - Strategies only work with docker and script.
  - A kubernetes rollback leaves objects that only the failed release added.
  - Nothing has run against a real cluster, Nomad, helm or proxy; only fakes.

## Starting prompt for a new session

> Read HANDOFF.md, CLAUDE.md and PLAN.md in /home/dark/Desktop/heroci. First fix the
> failing macOS CI job described in HANDOFF.md on a `fix/macos-ci` branch, then start M10
> (migration from GitHub Actions) on a new branch. Commit small, run `make check` before
> each push, merge each PR into main right away without waiting for CI, and update
> HANDOFF.md when you finish.
