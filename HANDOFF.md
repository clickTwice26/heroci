# HANDOFF.md: where heroci stands, for the next session

Updated 2026-12-22, after M13 (notifications and the dashboard). Written so that a session with **no memory of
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

- `main` holds M13 and this handoff. The working tree is
  clean. There are no open PRs, no tags and no releases.
- **M0–M11, M12 part 1 and M13 are merged.** heroci supports **Linux and macOS only** (the owner decided on
  2026-12-20); don't add Windows support. M10: part 1 is PR #16 (`hero migrate github-actions`), part 2 the
  PR after this file's last change (shadow mode, `hero compare`).
- **M10 ends with v1.0.0, which cannot be tagged yet**: releases wait for the signing key
  (below). Everything else for v1.0.0 is in place.
- Everything passes locally on Linux: `make check`, the e2e and chaos tests, and cross builds
  for darwin and linux/arm64. GitHub CI is green on all four jobs, macOS
  included, since PR #15. Check with `gh run list --repo clickTwice26/heroci --limit 5`.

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
  - run the cross builds (`GOOS=darwin go vet ./...`, `GOARCH=arm64 go build ./...`);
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

- **Never run a privileged container, or one with systemd in it, on the owner's machine.** One
  ended the owner's desktop session on 2026-12-20. Test systemd in CI (`test/systemd`).
- go.mod says `go 1.26.0`. The owner's machine has Go 1.27.4 and golangci-lint 2.14.0 (v2 config).
- `gh` is logged in as the repo owner. Git commits use the owner's name.
- The Docker daemon is **not running** on the owner's machine. The real-engine container
  test is opt-in (`HERO_TEST_CONTAINERS=1`), and every deploy-provider test uses fake
  programs (`ssh`, `docker`, `kubectl`, `helm`, `nomad`, `gcloud`, `aws`, `hero-provider-*`) written into a
  temp dir.

## Conventions you'll need

- Module `github.com/clickTwice26/heroci`, binary `hero` (`make build` → `./bin/hero`).
- **Dependencies** need an ADR in `docs/adr/`. The existing ones are 0001–0006 (yaml,
  sqlite, server config, markdown, MCP SDK, secrets cipher). **The next free number is 0007.**
- **Error codes** are `HERO-Exxxx` in `internal/errcode/codes.go`.
  - The table must stay sorted by code. Each entry is `{Code, Title, Help}`.
  - Read them with `errcode.Of(err)`, which returns `(Code, bool)`. There is no `errcode.Is`.
    The usage error is `errcode.Usage` (E0001).
  - Highest codes in use: E1301 (inputs), E1401/E1402 (migrate), E2101/E2102 (containers, no runner),
    E4007/E4008 (approvals), E5002, E6001/E6002 (secrets), E6101 (backup), E6201 (upgrade),
    E6301 (hero app, hero proxy), E6401 (notify).
- **Store migrations**: `internal/store/migrations/NNNN_name.sql`. The last is
  `0013_notifications.sql`, so the next is 0014. They are forward-only, one transaction each.
- **CLI**: commands are registered in `(a *App) commands()` in `internal/cli/cli.go`, one
  file per command. Helpers: `app.newFlags`, `parseFlags`, `addRemoteFlags`
  (`--server`, `--json`), `remote.connect`.
- **Config**: every new `hero.yml` or `server.yml` key also goes into
  `internal/schema/*.schema.json`; a test checks it, including inside `oneOf`. Validation
  lives in `internal/config`:
  - `deploy.go`: deploy and provider checks;
  - `providers.go`: helm, nomad and plugin; `cloud.go`: cloud_run and ecs;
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

## Visibility (M13), the part most recently built

- **Events**: `store/events.go` records them inside `moveRun`, `FinishDeploy`, `SkipDeploy` and
  `RequestApproval`; `store/notifications.go` is the outbox. A new kind goes in
  `store.EventKinds`, `notify/message.go`, the server schema and `docs/notifications.md`.
- **`internal/notify`**: `Channel` (Slack, Discord, Webhook, Email) and `Sender` (one loop per
  channel, wired in `server.go` next to the reporter). Channel errors must never contain the
  webhook URL (`withoutURL`). Config and validation: `server/notify.go`.
- **`internal/dashboard`**: templates and script in `assets/`; `sharedClient` keeps one
  connection for pages, each log stream has its own. It must only call methods that read.
- Not tried against real Slack, Discord or a real mail server.
- Metrics (Prometheus/OpenTelemetry) are future scope, by the owner's decision.

## OIDC issuer (M11 part 3)

- `internal/oidc`: `LoadOrCreateKey`, `Key.Sign`/`JWK`, `Issuer` (`Grant`, `Token`,
  `Handler` for discovery, JWKS and the token endpoint), `Job.Claims` (GitHub's names).
- Wiring: `server.Config.OIDC`; `server.New` makes the issuer and sets
  `worker.Deps.IDTokens`; routes in `httpServer`. `worker.Deps.idToken` grants per job (none
  in shadow mode) and masks the request token. `runner.Options.IDToken` / `JobEnv`
  (`runHereOrThere`); `agentapi.Task.Env` carries it to agents.
- `pipeline.GitHubEvent` maps heroci events to GitHub's (shared with actions).
- Converter: `internal/migrate/oidc.go` (`Permissions` in workflow.go).
- End-to-end test: `internal/server/oidc_test.go` (a job curls the token endpoint; the token
  is checked with the server's JWKS). Not tried against a real cloud: that needs a public
  https issuer.

## Marketplace actions (M11 part 2)

- `internal/actions`: `ParseRef`, `Cache.Fetch` (git into `<dir>/<owner>/<repo>/<sha>`),
  `Load` (action.yml), `Eval`/`Interpolate`/`Condition` (GitHub expressions),
  `commandWriter` (workflow commands), `ParseFile` (shared with `$HERO_OUTPUT`), and a
  per-job `Runner` with `composite.go`, `node.go`, `docker.go`. It runs processes only
  through the `Host` interface.
- `internal/runner/actions.go`: `jobState` (`$GITHUB_ENV`/`PATH` additions, step outputs,
  post steps), `actionHost` (runs in the job container unless `OnHost`; strips the job's
  secrets), `runPosts`. `Options.ActionsDir`, `Repo`, `RunID`; the server's
  `<data_dir>/actions`, the agent's `<dir>/actions`, `hero run`'s user cache.
- Converter: `internal/migrate/uses.go`; job outputs in `jobs.go` (`outputs` returns the
  last step's script).
- Real-engine test: `HERO_TEST_CONTAINERS=1 go test ./internal/actions/ -run Docker`
  (passes; here it needed `DOCKER_CONTEXT=default`, as Docker Desktop was not running).
- Not tried against real marketplace actions from github.com in a session: tests use local
  actions and a fake `file://` GitHub.

## on.after (M11 part 1)

- `config.After` (`on.after`), `pipeline.EventAfter`. `server/after.go`: the `follower`
  loop (every 10 s) reads hero.yml on each repository's default branch
  (`defaultFile`, shared with the scheduler), lists runs ended since its cursor
  (`store.RunsFinished`, `after_checks`, migration 0012) and queues one run per check with
  `Parent` set (`store.RecordAfterCheck`, optimistic like schedules). `maxAfterLevels` = 3.
- Converter: `internal/migrate/after.go` (`follows`, `followTriggers`, `followNeeds`);
  `conclusion()` in `ghexpr.go`.

## Parity gaps (after M10)

- `paths:`: `pipeline.PathsMatch` (ordered patterns, `!` excludes), `workspace.Mirrors.ChangedFiles`
  (merge base, `git diff --name-only -z`), applied in `worker/paths.go`. Push runs keep the
  push's `before` commit (`runs.before_sha`, migration 0011).
- Tag runs: `github.Push.Tag()/Commit()` (annotated tags build `head_commit`), intake queues
  event `tag` with the tag as ref; `worker.runInfo` sets `Info.Tag`; runner env `HERO_TAG`,
  `HERO_REF`; `tag` in expressions.
- Matrix: `config.Matrix{Values, Include, Exclude}` (hand-written YAML), `pipeline.Expand`.
- Outputs: `runner/outputs.go` (the file, its parser), `RunJob` returns outputs,
  `pipeline.Job.NeedOutputs` (filled by `Run` before a job starts, sent to agents with the
  job), `agentapi.Result.Outputs`, `expr.Env.Optional`.
- Converter: `paths`/`paths-ignore`, tags, include/exclude, outputs, `ref_name` → `HERO_REF`,
  tag conditions. heroci's own workflows convert with only actions, `vars.*` and
  `github.token` left for a person.

## Migration (M10)

- `internal/migrate`: `Parse` (one workflow) → `Convert([]*Workflow)` → `Result{File, YAML, Report}`.
  `LoadDir` reads `.github/workflows`. Files: `workflow.go` (GitHub's types; every struct keeps
  `Keys` so unknown keys get reported), `ghexpr.go` (`${{ }}` → shell vars, `if:` → heroci
  expressions), `convert.go`, `triggers.go` (incl. merging several workflows with per-job
  `if:` guards), `jobs.go`, `steps.go`, `matrix.go`, `containers.go`, `actions.go`,
  `report.go`.
- **The promise:** the output always passes `config.Parse`. What can't convert is reported and
  made safe (`if: false`, or a `placeholder` step that exits 1). `FuzzConvert` enforces it;
  run `go test -run xxx -fuzz FuzzConvert -fuzztime 60s ./internal/migrate/` after changes.
- Report items link to sections of `docs/migrate.md` (constants in `report.go`); a test checks
  the sections exist and that the guide's example is exactly what the converter writes.
- `config.Marshal` writes a `File` back out (all config yaml tags now have `omitempty`).
- CLI `internal/cli/migrate.go`; MCP `internal/mcpserver/migrate_tools.go`
  (`convert_github_actions`, preview only) and the `migrate_github_actions` prompt.
- **Shadow mode**: `shadow: true` on a repo in server.yml. `Config.Reports` is false for it and
  `worker.Deps.Shadow` makes `deployAll` skip deploys. Decided (owner did not object): shadow
  runs post nothing to GitHub.
- **`hero compare`**: `runs.compare` in `internal/server/api_compare.go` takes the newest run
  per commit and `github.API.CommitChecks` (check runs of the `github-actions` app, Checks
  API, so no new App permission), summarized as success/failure/pending/none. Needs the
  `github` section; GitHub errors show per commit. CLI `internal/cli/compare.go`, MCP
  `compare_with_github_actions`.

## Deploy engine (M4 + M9)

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
  - `cloud_run` (`cloudrun.go`) and `ecs`: existing services only, through `gcloud` and `aws`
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

1. **v1.0.0**, once the owner has set the release key (see "Waiting on the owner"): tag
   `v1.0.0` (after or instead of `v0.1.0`; ask the owner). PLAN §14 has the support promises
   that start then.
2. **Plain VPS deploys are the focus** (the owner decided on 2026-12-20). Don't build more
   third-party cloud integrations: the rest of M12 (parts 2–5 in PLAN §17) is on hold until
   the owner asks. Cloud Run and ECS (part 1) stay as they are.
   - Done: `hero app allow` / `hero app restart` (`internal/apps`), so `release` works under
     the sandboxed unit. Tested by CI's `systemd` job (`test/systemd`).
   - Done: `hero proxy allow`, the same for nginx, HAProxy and Traefik strategies. hero.yml
     without `file:` sends backends to a root helper (`hero proxy apply`), which validates
     them and writes the file. CI rolls out through real nginx; HAProxy and Traefik have
     only unit tests.
   - Done: M13 visibility. Nothing after it is planned; ask the owner what is next.
3. OIDC follow-ups, if wanted: a key rotation command (publish old and new keys for a
   while), ID tokens for `deploy:`.
4. Actions follow-ups, if wanted: `$GITHUB_ENV`/`$GITHUB_PATH` for `run:` steps too (the
   converter still reports them), a per-run GitHub token from the GitHub App installation
   (would make `github.token` work), `hashFiles()` in actions' expressions.

## Known gaps carried forward (also in PLAN §17 *As built* rows)

- From M10: no `include:`/`.hero/*.yml`, so workflows merge into one file; no
  `branches-ignore`/`tags-ignore`; no `steps.<id>.outputs` (only job outputs).
- `hero init` hasn't been built. It should also write an `AGENTS.md` into user repos.
- Per-server `mcp.toml` and the `list_servers` MCP tool are not built. Also from M6:
  run-log MCP resources, `hero mcp install`, and the static docs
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
  - Nothing has run against a real cluster, Nomad, helm or proxy; only fakes. The same goes for
    Cloud Run and ECS (M12).

## Starting prompt for a new session

> Read HANDOFF.md, CLAUDE.md and PLAN.md in /home/dark/Desktop/heroci. M0–M11,
> M12 part 1 and M13 are done. The rest of M12 is on hold: focus on plain VPS deploys, and ask the owner what is next. Support Linux and macOS only. Commit small, run `make check` before each push, merge each PR into main right
> away without waiting for CI, and update HANDOFF.md when you finish.
