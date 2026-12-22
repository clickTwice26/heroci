# heroci — Plan

> A fast, **very reliable**, self-hosted CI/CD and deploy tool written in Go.
> One binary (`hero`). It runs on your servers, listens to GitHub, builds, tests and
> deploys any kind of backend. You control it from your laptop — by hand, or through an
> AI agent using the built-in MCP server and docs.

**Contents**

1. Why GitHub Actions is slow
2. Principles
3. The big picture
4. Key design decisions
5. Reliability and fail-safety
6. The pipeline file `hero.yml`
7. GitHub Actions feature parity
8. Deploying every kind of backend
9. Migration (from GitHub Actions, between versions, app databases, between servers)
10. Security model
11. Install and connect
12. Docs web UI, MCP server and AI agents
13. Guidelines and documentation set
14. Support policy
15. Code quality and project layout
16. Testing strategy
17. Roadmap
18. Defaults chosen
19. Success criteria

---

## 1. Why GitHub Actions + deploy pipelines are slow

| Where time is lost in GitHub Actions | How heroci removes it |
|---|---|
| Waiting in the queue for a runner | Your own machines are always on. Jobs start in milliseconds. |
| A fresh VM every run, so everything is installed again | **Warm** runners: toolchains, Docker layers and dependencies stay on disk. |
| Full `git clone` every run | A local **git mirror** per repo: `git fetch` (new commits only) + `git worktree` (instant). |
| `actions/cache` uploads/downloads over the network | Cache is a **local folder**, keyed by file hashes. |
| Build → upload artifact → download in deploy job | Build **where you deploy** (or stream directly runner → target). |
| Jobs run one after another | Steps form a **graph (DAG)**; independent steps run in parallel. |
| Steps re-run when nothing they depend on changed | **Step skipping** by hash of declared `inputs`. |

**Goal:** for a typical cached app, `git push` → live in production in **under 15 seconds**.

---

## 2. Principles (non-negotiable — it is open source and runs production)

1. **Reliable before fast.** A deploy tool that is fast but sometimes breaks production is useless.
   Every feature must answer: *what happens if the process dies right here?*
2. **Fail safe.** When in doubt, stop and keep the last good state running. Never leave an app half-deployed.
3. **Readable first.** Code should read like a well-written book. Short functions, clear names, no magic.
4. **Standard library first.** Few dependencies, each one justified (§15.2).
5. **One static binary.** No runtime, no database server, nothing extra to run heroci itself.
6. **Secure by default.** The safe option is the default. Unsafe options need an explicit flag.
7. **Same engine everywhere.** `hero run` on your laptop uses exactly the server's code path.
8. **Documented for humans and machines.** Every command, config key, error code and MCP tool is
   documented, versioned and searchable — usable by a person or an AI agent.
9. **Backwards compatible.** Upgrading heroci never breaks a working `hero.yml` or loses data.

---

## 3. The big picture

```
   Developer laptop                                   Server(s)
 ┌──────────────────────────┐     SSH      ┌───────────────────────────────────────────┐
 │ hero (CLI)               │ ───────────▶ │ hero serve   (controller, systemd)        │
 │ hero mcp  ◀── AI agent   │ (no new port)│  webhook inbox → queue → scheduler        │
 │ hero docs → localhost UI │              │  SQLite (WAL) · journal · logs · cache    │
 └──────────────────────────┘              │        │                                  │
                                           │        ▼   dispatch jobs (mTLS)           │
   GitHub                                  │  ┌─────────────┐  ┌─────────────┐         │
 ┌──────────────────────────┐  webhook     │  │ hero agent  │  │ hero agent  │  ...    │
 │ push / PR / tag / release│ ───────────▶ │  │ linux/amd64 │  │ macos/arm64 │         │
 │ checks + statuses     ◀──┼─ GitHub App ─│  └──────┬──────┘  └─────────────┘         │
 └──────────────────────────┘              └─────────┼─────────────────────────────────┘
                                                     ▼
                              Deploy targets: same host · SSH hosts · Docker · Kubernetes ·
                              cloud (AWS / GCP / Azure / Fly / Cloudflare …) via providers
```

One binary, `hero`, with these roles:

| Role | Where | Purpose |
|---|---|---|
| `hero serve` | Server | Controller: webhooks, queue, state, scheduling, GitHub reporting. Also runs jobs itself (built-in agent), so a single server is enough to start. |
| `hero agent` | Any extra machine | Optional extra runner (other OS/arch, GPU, more CPU). Labels like GitHub self-hosted runners. |
| `hero <command>` | Laptop | CLI over SSH. |
| `hero mcp` | Laptop | MCP server for AI agents (stdio), uses the same SSH connection. |
| `hero docs` | Laptop | Local docs web UI, fully offline, embedded in the binary. |

---

## 4. Key design decisions

### 4.1 Control channel: SSH, not a new open port
The CLI works like `git` over SSH: `ssh hero@server hero rpc` → unix socket → daemon.
Reuses your SSH keys; the key is restricted to `command="hero rpc"` (no shell).
Protocol: **JSON lines**, versioned (`{"v":1,...}`), easy to read and test.
The **only** public endpoint is the GitHub webhook receiver.

### 4.2 Controller ↔ agents: mutual TLS
Agents connect **outbound** to the controller (works behind NAT), authenticated with mTLS
certificates issued by the controller's own small CA (`hero agent join <one-time-token>`).
Certificates are short-lived and rotated automatically; an agent can be revoked instantly.

### 4.3 Triggering: GitHub webhooks (+ reconciliation)
HMAC-SHA256 verified before parsing, size/rate limits, replay protection.
TLS by built-in Let's Encrypt (`autocert`) or behind your Caddy/Nginx.
Polling mode for servers unreachable from the internet. See §5.3 for "never miss a push".

### 4.4 GitHub auth: GitHub App
Short-lived (1h) installation tokens, minimal permissions
(`contents:read`, `statuses:write`, `checks:write`, `pull_requests:write`, `metadata:read`).
Fine-grained PAT as a simple alternative.

### 4.5 Storage
- **SQLite in WAL mode** (pure Go, no CGO) — runs, jobs, steps, deploys, releases, audit log.
- **Plain files** for logs, git mirrors, cache, releases.

```
/var/lib/hero/
  hero.db  hero.db-wal            # state (WAL mode, fsync on commit)
  inbox/                          # raw webhook deliveries, written before 200 OK
  journal/                        # deploy journals (see §5.4)
  repos/<owner>/<repo>.git        # bare mirrors
  work/<job-id>/                  # worktree per job (deleted after)
  cache/<hash>/                   # content-addressed cache
  artifacts/<run-id>/             # artifacts with retention
  logs/<run-id>/<job>/<step>.log
  releases/<app>/<env>/<id>/      # deployed releases (rollback)
  backups/                        # automatic DB snapshots
/etc/hero/
  server.yml                      # server config (validated, versioned)
  secrets.key                     # master key (0600) or systemd credential
```

---

## 5. Reliability and fail-safety

This is the heart of the project. The rule: **every state change is written to disk before it
happens, and every action can be safely resumed or undone after a crash.**

### 5.1 Explicit state machines
Runs, jobs, steps and deploys each have a small, documented state machine, e.g.:

```
deploy:  queued → preparing → migrating → switching → verifying → live
                      │            │           │            │
                      └────────────┴───────────┴────────────┴──▶ rolling_back → rolled_back
                                                                       └──▶ failed_needs_attention
```

- Transitions are a single SQLite transaction; illegal transitions are impossible by code
  (one function `transition(from, to)` with a table of allowed moves, fully unit-tested).
- Every transition is also an **audit log** entry (who/what: webhook, CLI user, MCP agent, schedule).

### 5.2 Crash recovery (daemon restart, kill -9, power loss)
On startup the daemon runs **recovery** before accepting work:

| Found in state | Action |
|---|---|
| Step `running`, process gone | Mark `interrupted`; retry the job if `retry` allows, else fail cleanly and report to GitHub. |
| Deploy `preparing` / `migrating` | Old release still live → mark `aborted`, clean up the half-built release. |
| Deploy `switching` / `verifying` | Read the **deploy journal** (§5.4) → finish verifying, or roll back to the last known-good release. |
| Webhook in `inbox/` not processed | Process it now (idempotent by delivery ID). |

Running jobs survive a **controller** restart where possible: agents keep running their step,
buffer logs locally, and re-attach when the controller is back.

### 5.3 Never miss a push
1. Webhook body is written to `inbox/` and fsynced **before** answering `200 OK`.
2. Processing is idempotent (keyed by `X-GitHub-Delivery` and commit SHA).
3. A **reconciliation loop** (every few minutes) compares branch heads (`git ls-remote`) with what
   heroci has seen, and uses GitHub's "redeliver failed deliveries" API. A missed webhook is
   caught within minutes, automatically.

### 5.4 Deploy journal and safe deploys
- Every deploy writes an append-only journal file: each step it is about to do, then "done".
  Recovery replays it. All deploy steps are written to be **idempotent**.
- **Last known-good release** is always kept and never garbage-collected.
- **Health checks** (HTTP, TCP, command) with retries + "must stay healthy for N seconds".
- **Automatic rollback** on failed health check, failed migration or timeout.
- **Deploy lock** per environment; superseded queued deploys are cancelled.
- **Freeze**: `hero freeze production` blocks all deploys (incidents, holidays).
- **Circuit breaker**: after N failed deploys in a row, auto-deploy for that environment pauses
  and notifies you, instead of hammering production.

### 5.5 Resource safety
- **Disk:** pre-flight free-space check before every job; reserved space so heroci can always
  write its own state; automatic GC of worktrees, cache (LRU), artifacts and logs by retention.
- **Timeouts everywhere:** step, job, run, deploy, health check, every network call.
- **Process control:** each step in its own process group/cgroup; on timeout → SIGTERM, grace, SIGKILL
  for the whole tree. No orphan processes.
- **Resource limits:** CPU, memory, max processes per job (systemd/cgroups v2).
- **Backpressure:** bounded queues; overload never crashes the daemon, it queues or rejects with a clear message.

### 5.6 Network failures
Retries with exponential backoff + jitter for GitHub API, git fetch, registry pulls, SSH targets.
GitHub status updates are queued in an **outbox** and delivered eventually, so a GitHub outage
never blocks or fails a deploy.

### 5.7 The daemon itself
- systemd `Restart=always` + **watchdog** (`sd_notify`): a hung daemon is restarted.
- **Graceful shutdown/upgrade:** stop taking new jobs, let running deploys finish (with a limit).
- **Self-upgrade with rollback:** `hero upgrade` downloads + verifies the signed binary, backs up
  the DB, runs schema migrations, starts the new version; if it fails its self-check, the old
  binary and DB backup are restored automatically.
- **Automatic backups:** online SQLite snapshot daily + before every upgrade/migration.
  `hero backup` / `hero restore` for disaster recovery.
- **Self-monitoring:** `/healthz` (local), `hero doctor`; Prometheus metrics later (§17, future).

### 5.8 Proving it
Reliability is tested, not hoped for (details §16): fault-injection tests that `kill -9` the
daemon at **every** state transition and assert recovery leaves a correct, running app.

---

## 6. The pipeline file: `hero.yml`

Small and obvious. A JSON Schema (`hero schema`) gives editor autocompletion and lets AI agents
validate what they write.

```yaml
version: 1

on:
  push:     { branches: [main], paths: ["src/**", "go.*"] }
  pull_request: { branches: [main] }
  tag:      ["v*"]
  schedule: ["0 3 * * *"]            # nightly
  manual:                            # hero run --input level=full
    inputs: { level: { default: quick, options: [quick, full] } }

concurrency: { group: "deploy-${branch}", cancel_in_progress: true }

env: { GOFLAGS: -mod=readonly }

cache:
  - key: [go.sum]
    paths: [~/go/pkg/mod]

jobs:
  test:
    runs_on: [linux]
    matrix: { go: ["1.26", "1.27"] }
    services:
      postgres: { image: postgres:17, env: { POSTGRES_PASSWORD: test }, health: pg_isready }
    steps:
      - run: go vet ./...
      - run: go test -race ./...
        inputs: ["**/*.go", go.sum]   # skipped if unchanged since last green run
        retry: { attempts: 2, only_on: flaky }

  build:
    needs: [test]
    steps:
      - run: go build -o dist/app ./cmd/app
    artifacts: { paths: [dist/app], retention: 30d }
    outputs: { version: "${git.short_sha}" }

deploy:
  production:
    needs: [build]
    when: "branch == 'main'"
    approval: required               # waits for `hero approve`
    provider: release                # see §8
    files: [dist/app, migrations/]
    to: /srv/myapp
    migrate: ./dist/app migrate      # §9.3
    restart: sudo systemctl restart myapp   # a command; see docs/deploy.md
    health: { url: http://127.0.0.1:8080/healthz, stable_for: 10s, timeout: 60s }
    keep: 5
    secrets: [DATABASE_URL, STRIPE_KEY]
```

**Rules**
- Order only comes from `needs`; cycles rejected with a clear error and line number.
- Every step/job/deploy has a timeout (defaults: 15m / 60m / 30m).
- Secrets only reach steps/deploys that list them.
- Expressions (`when`, `if`) use a **tiny, safe, documented** evaluator: comparisons, `&&`, `||`,
  `!`, a few functions (`changed("path/**")`, `success()`, `failure()`). No code execution.
- Reusable pieces: `include: [.hero/common.yml]` and step **templates** (like composite actions).
- `hero validate` and `hero plan` show exactly what would run and why, before running anything.

---

## 7. GitHub Actions feature parity

Goal: anything you do in GitHub Actions has a direct heroci equivalent. Honest status column:
**v1** = in the first stable release, **later** = on the roadmap (§17).

| GitHub Actions | heroci | When |
|---|---|---|
| `on: push / pull_request` with branch + path filters | `on.push`, `on.pull_request`, `paths` | v1 |
| Tags, releases | `on.tag`, `on.release` | v1 |
| `schedule` (cron) | `on.schedule` | v1 |
| `workflow_dispatch` with inputs | `on.manual` + `hero run --input` / MCP | v1 |
| `repository_dispatch` / API trigger | `hero trigger` + signed HTTP trigger endpoint | v1 |
| `workflow_run` (after another workflow) | `on.after: [{ repo: x, status: [success] }]` across repositories; within one, `needs:` | M11 |
| Multiple workflow files | Multiple files in `.hero/*.yml` | v1 |
| Jobs, `needs`, steps | Same | v1 |
| `if:` conditions, `continue-on-error`, `timeout-minutes` | `if`, `allow_failure`, `timeout` | v1 |
| `strategy.matrix` (+ include/exclude, fail-fast, max-parallel) | `matrix` (same options) | v1 |
| Env vars, contexts (`github.sha`, `github.ref` …) | `env`, `${git.sha}`, `${branch}` …(documented list) | v1 |
| Secrets (repo / environment / org) | Encrypted secrets scoped per repo / env / global | v1 |
| Variables (non-secret) | `hero vars` | v1 |
| Environments + protection rules + required reviewers | `deploy.<env>` + `approval` + allowed branches | v1 |
| `concurrency` + `cancel-in-progress` | Same | v1 |
| Job outputs / step outputs | `outputs` | v1 |
| Artifacts upload/download + retention | `artifacts` | v1 |
| `actions/cache` | `cache` (local, faster) | v1 |
| Service containers (postgres, redis…) | `services` | v1 |
| `container:` job image | `container:` (Docker/Podman) | v1 |
| Self-hosted runners with labels | `hero agent` + `runs_on` labels | v1 |
| Linux / macOS / Windows runners | Linux + macOS agents; Windows is not supported | v1 |
| Commit statuses, Checks API, annotations | Checks with annotations (parses `file:line: msg`) | v1 |
| PR comments, job summary | `summary.md` per run, optional PR comment | v1 |
| Re-run failed jobs / all jobs | `hero rerun <run> [--failed]` | v1 |
| Status badges | `/badge/<repo>/<pipeline>.svg` | v1 |
| Composite actions / reusable workflows | `templates` and `include` | v1 |
| Marketplace actions (`uses: actions/x@v4`) | Compatibility layer for **composite, Docker and Node** actions (pinned by SHA, sandboxed) | M11 |
| OIDC tokens for cloud login | heroci acts as an OIDC issuer (AWS/GCP/Azure keyless auth) | M11 |
| Debugging a failed job (`tmate`) | `hero debug <run> <step>` opens a shell in the exact failed workspace | v1 |
| Log grouping, live logs, download | Live streaming, groups, `hero logs --download` | v1 |
| Dependabot-style updates | Out of scope (use Renovate/Dependabot) | — |

---

## 8. Deploying every kind of backend

### 8.1 Providers (plugin architecture)
Every deploy method is a **provider** implementing one small Go interface:

```go
// Provider deploys a release to a target and can undo it.
type Provider interface {
    Prepare(ctx context.Context, r Release) error   // upload / build, no traffic change
    Activate(ctx context.Context, r Release) error  // switch traffic to r
    Verify(ctx context.Context, r Release) error    // health checks
    Rollback(ctx context.Context, to Release) error // return to a known-good release
}
```

> **As built (M4):** providers implement `Prepare` (returns the directory the new release
> lives in, where `migrate` and command health checks run), `Activate`, `Rollback` and
> `Cleanup(keep)`. Health checks are not a provider method: the engine runs them the same
> way for every provider, so no provider can get them wrong. External providers will speak
> these calls.

Built-in providers are packages in `internal/deploy/<name>`. **External providers** are plain
executables (`hero-provider-<name>`) speaking the same 4 calls as JSON over stdin/stdout — anyone
can write one in any language without touching the core.

### 8.2 Built-in providers

| Provider | Covers |
|---|---|
| `release` | Atomic symlink releases + systemd restart. Go, Rust, C/C++ binaries; Node (PM2/systemd); Python (Gunicorn/Uvicorn); PHP-FPM (Laravel, Symfony); Ruby (Puma); Java/Kotlin JARs; .NET; Elixir releases; static sites. |
| `docker` | Build image, tag with SHA, replace container with health check. |
| `compose` | `docker compose` / `podman compose` stacks. |
| `kubernetes` | `kubectl apply`, Kustomize, Helm; waits for rollout status; `rollout undo` on failure. |
| `ssh` | Any of the above on remote hosts over SSH (host groups, parallel or rolling). |
| `nomad` | HashiCorp Nomad jobs. |
| `script` | Your own deploy script, with heroci's journal, lock, health check and rollback hooks. |
| `cloud/*` (later) | AWS (ECS, Lambda, Elastic Beanstalk), GCP Cloud Run, Azure App Service, Fly.io, Render, Railway, Cloudflare Workers, DigitalOcean App Platform — via their CLIs/APIs, keyless auth through OIDC. |

### 8.3 Rollout strategies (work with every provider that supports traffic control)

| Strategy | What happens | Downtime |
|---|---|---|
| `recreate` | Stop old, start new. | Short |
| `release` (symlink + restart / socket activation) | Atomic switch. | ~0 (zero with socket activation or reload) |
| `blue_green` | Start new next to old on another port, health check, switch the reverse proxy (Caddy, Nginx, Traefik, HAProxy built-in adapters), keep old warm for instant rollback. | Zero |
| `rolling` | Host by host / batch by batch, stop on first failure. | Zero |
| `canary` | Send X% of traffic to new, watch health/error rate, then promote or roll back. | Zero |

### 8.4 Not just web servers
Background workers and queues (graceful drain before restart), cron jobs, multi-service apps
(deploy several services in a defined order), database migrations (§9.3), static assets/CDN
purge, post-deploy smoke tests.

---

## 9. Migration

### 9.1 From GitHub Actions to heroci
- `hero migrate github-actions` reads `.github/workflows/*.yml` and writes `.hero/*.yml`.
- It prints a **report**: what was converted 1:1, what was mapped (with explanation), what needs
  manual work (with a docs link for each item). Nothing is silently dropped.
- **Shadow mode:** run heroci next to GitHub Actions on the same commits without deploying;
  `hero compare` shows both results side by side. Switch over when you trust it.
- Step-by-step migration guide in the docs, with examples for common workflows.

### 9.2 heroci's own upgrades (never break, never lose data)
- **DB schema migrations** embedded in the binary, numbered, forward-only, each in a transaction,
  with a DB backup taken first. Tested by upgrading from **every previous minor release**.
- **Config versioning:** `version: 1` in `hero.yml` and `server.yml`. A new config version comes
  with `hero migrate config` (automatic rewrite + diff). Old versions keep working for at least
  one major release.
- **Protocol versioning:** CLI, agents and controller negotiate the protocol version; a newer CLI
  works with an older server (and tells you what it can't do).
- Rolling upgrade of agents: controller supports agents one minor version behind.

### 9.3 Your app's database migrations during deploy
- `migrate:` runs **once per deploy**, under a lock, **before** traffic switches.
- If the migration fails → deploy stops, old release keeps running, nothing switched.
- Supports any tool: golang-migrate, goose, Atlas, Flyway, Liquibase, Alembic, Django, Rails,
  Laravel, Prisma, EF Core… (it just runs your command).
- Docs guide on **expand/contract** migrations so rollbacks stay safe; heroci warns if a deploy
  marked `rollback_safe: false` is rolled back.
- Optional: snapshot hook before migrating (e.g. `pg_dump`, managed DB snapshot).

### 9.4 Moving heroci to a new server
`hero backup --out backup.tar.zst` (DB, config, encrypted secrets, release metadata) →
`hero restore backup.tar.zst` on the new server → `hero doctor`. Documented runbook.

---

## 10. Security model

| Threat | Defence |
|---|---|
| Fake webhooks | HMAC-SHA256 before parsing; replay protection; size and rate limits. |
| Stolen CLI access | No public API; SSH keys restricted to `command="hero rpc"`. |
| Rogue agent | mTLS with short-lived certs, revocable; agents only get jobs matching their labels. |
| Secrets at rest | XChaCha20-Poly1305, master key `0600` or systemd `LoadCredential`. |
| Secrets in logs | All secret values (and base64/URL-encoded forms) masked as `***`. |
| Untrusted PR code | Fork PRs off by default; when on: no secrets, no deploy, sandboxed. |
| Build step damaging the host | Unprivileged user, cgroup limits, timeouts, optional rootless container per job. |
| Daemon compromise | systemd hardening (`NoNewPrivileges`, `ProtectSystem=strict`, `PrivateTmp` …). Never runs as root; `restart:` goes through a root-owned systemd socket that restarts one service (`hero app allow`); sudo cannot work under `NoNewPrivileges`. |
| AI agent doing damage | MCP permission tiers, read-only by default, approvals for production, full audit log (§12.3). |
| Third-party actions/providers | Pinned by SHA, run sandboxed, never get secrets unless listed. |
| Supply chain of heroci | Reproducible builds, cosign-signed releases, SBOM, SLSA provenance, `govulncheck`. |

`SECURITY.md` describes private vulnerability reporting and response times.

---

## 11. Install and connect

```bash
curl -fsSL https://heroci.dev/install.sh | sh    # verifies checksum + signature
hero connect root@my-server.com                  # sets up the server over SSH, shows each step first
cd myapp
hero init                                        # detects stack, writes hero.yml
hero link                                        # registers repo, creates the GitHub webhook
hero secrets set DATABASE_URL                    # read from stdin, never argv
git push                                         # 🚀
```

Add a runner: `hero agent add user@build-box --labels linux,arm64,gpu`.

Everyday commands (all support `--json` and documented exit codes):

```bash
hero status | logs -f | run [--remote] | rerun | cancel | debug
hero deploy <env> | rollback <env> | releases <env> | approve | freeze | unfreeze
hero secrets | vars | agents | doctor | backup | restore | upgrade
hero docs | mcp | schema | validate | plan | migrate github-actions
```

---

## 12. Docs web UI, MCP server and AI agents

Goal: an AI agent on your computer (Claude Code, Cursor, any MCP client) can **set up, operate and
debug heroci by itself**, by reading the docs and calling safe tools.

### 12.1 Docs web UI — `hero docs`
- All docs are Markdown in `docs/`, **embedded in the binary** (`go:embed`). `hero docs` starts a
  local server (`http://127.0.0.1:7777`) and opens the browser. Works **offline**, and always
  matches the exact installed version.
- Clean UI: sidebar, full-text search, dark mode, copy buttons, versioned (shows the docs of your
  installed version).
- Same docs published at `heroci.dev/docs` (static build from the same source).
- Dashboard (`hero docs --dashboard`, built in M13): read-only view of runs, logs and deploys
  through the same SSH connection. Never exposed on a public interface.

### 12.2 Built for machines too
- **`/llms.txt`** and **`/llms-full.txt`** — the standard entry points for AI agents.
- Every page also served as raw Markdown (`/docs/deploy/blue-green.md`).
- **`/api/search?q=`** returns JSON results.
- **JSON Schema** for `hero.yml` and `server.yml` (`hero schema`), so agents validate before committing.
- **Stable error codes** (`HERO-E1042`). Every error message prints its code and a docs link;
  `hero explain HERO-E1042` prints the fix. Each code has its own docs page.
- Every CLI command: `--json` output, non-interactive mode (`--yes` only where safe), documented
  exit codes. The CLI reference docs are **generated from the code**, so they can't drift.

### 12.3 MCP server — `hero mcp`
Runs locally (stdio), uses your existing heroci SSH connection. Built with the official Go MCP SDK.

**Tools**

| Tier | Tools |
|---|---|
| `read` (default) | `list_servers`, `list_repos`, `list_runs`, `get_run`, `get_logs` (tail / range / grep, paginated), `get_artifact_list`, `list_releases`, `get_deploy_status`, `server_doctor`, `list_secret_names` (names only, never values), `validate_config`, `plan_pipeline`, `explain_error`, `search_docs`, `get_doc`, `get_schema`, `convert_github_actions` (preview only) |
| `operate` (opt-in) | `trigger_run`, `rerun`, `cancel_run`, `deploy` (non-production envs), `approve` (non-production) |
| `production` (opt-in, separate) | `deploy` / `rollback` / `freeze` on protected environments — and still requires **human approval** in the CLI unless explicitly configured otherwise |

**Resources:** docs pages, JSON schemas, run logs (`hero://runs/<id>/logs`).
**Prompts:** "Set up heroci for this repo", "Why did my run fail?", "Migrate my GitHub Actions",
"Add a blue-green deploy".

**Safety rules**
- Permission tiers configured in `~/.config/hero/mcp.toml`, per server and per environment.
- Secret **values** are never readable through MCP. Logs given to the agent are already masked.
- Every MCP action is in the audit log as `actor: mcp (<client name>)`.
- Destructive tools require a `reason` argument (recorded) and support `dry_run`.
- Setup guide in docs for Claude Code, Cursor, VS Code, and any MCP client
  (`hero mcp install --client claude-code` writes the config for you).

### 12.4 `AGENTS.md`
In the heroci repo (for AI agents contributing to heroci) and generated by `hero init` in user
repos (tells any coding agent how this project deploys, which commands are safe, and where docs are).

---

## 13. Guidelines and documentation set

**For users** (in `docs/`, shown in `hero docs`)
- Quickstart (5 minutes), Concepts, `hero.yml` reference (generated from the schema), CLI reference
  (generated), Error code reference (generated).
- Recipes per stack: Go, Rust, Node, Python, PHP, Ruby, Java, .NET, Elixir, Docker, Kubernetes, static.
- Deploy guides per provider and strategy; database migration guide (expand/contract).
- Migrating from GitHub Actions (with side-by-side examples).
- Operations runbook: backup, restore, upgrade, disaster recovery, moving servers, scaling agents.
- Security hardening guide; Troubleshooting (symptom → cause → fix).
- AI agents & MCP guide.

**For contributors** (in the repo root and `docs/contributing/`)
- `CONTRIBUTING.md` — setup, how to run tests, PR process.
- `STYLE.md` — the coding guideline (§15.3), with good/bad examples.
- `ARCHITECTURE.md` — packages, data flow, state machines (diagrams).
- `docs/adr/` — Architecture Decision Records: every big decision and why.
- `RELIABILITY.md` — the "what if it crashes here?" checklist every PR touching state must answer.
- Review checklist, issue/PR templates, `CODE_OF_CONDUCT.md`, `SECURITY.md`, `AGENTS.md`.

Docs are part of "done": a feature PR without docs is not merged. CI checks broken links and that
every error code and config key is documented.

---

## 14. Support policy

- **Semantic versioning.** No breaking changes in minor versions.
- **Release cadence:** minor every ~6–8 weeks, patch when needed. **LTS** release yearly with
  12 months of security and critical fixes.
- **Deprecation:** warnings for at least 2 minor versions (shown in CLI, logs and `hero doctor`)
  before anything is removed; every removal has a migration path in docs.
- **Support matrix** (documented and tested in CI): Ubuntu LTS, Debian stable, RHEL/Rocky/Alma,
  Fedora, Alpine, Arch for servers; Linux and macOS for CLI/agents; amd64 and arm64.
- **`hero support-bundle`** — one redacted archive (versions, config without secrets, recent
  errors, doctor output) to attach to bug reports.
- Community support via GitHub Discussions; issue templates for bug / feature / security.

---

## 15. Code quality and project layout

### 15.1 Layout

```
heroci/
├── cmd/hero/main.go           # tiny: parse args, call cli.Run
├── internal/
│   ├── cli/                   # one file per command
│   ├── config/                # hero.yml / server.yml parsing, validation, schema, config migrations
│   ├── expr/                  # tiny safe expression evaluator
│   ├── pipeline/              # DAG, matrix expansion, planning, skipping
│   ├── state/                 # state machines + transition table
│   ├── scheduler/             # queue, concurrency groups, agent matching
│   ├── runner/                # run a step: process groups, cgroups, timeouts, logs
│   ├── agent/                 # agent side + mTLS join
│   ├── workspace/             # git mirror, fetch, worktree
│   ├── cache/  artifacts/     # content-addressed cache, artifacts + retention
│   ├── services/              # service containers for jobs
│   ├── deploy/                # Provider interface, journal, locks, health, rollback
│   │   ├── release/ docker/ compose/ kubernetes/ ssh/ nomad/ script/ external/
│   │   └── strategy/          # recreate, blue_green, rolling, canary
│   ├── github/                # webhooks, App auth, checks, outbox, reconciliation
│   ├── ghaconvert/            # GitHub Actions → hero.yml converter
│   ├── secrets/               # encrypted store, masking
│   ├── store/                 # SQLite + embedded schema migrations + backup
│   ├── server/                # daemon, inbox, recovery, watchdog, upgrade
│   ├── rpc/                   # JSON-lines protocol over SSH
│   ├── mcp/                   # MCP server, tool tiers, audit
│   ├── docsui/                # embedded docs web UI, search, llms.txt
│   ├── errcode/               # stable error codes + messages + doc links
│   └── provision/             # hero connect / agent add, systemd units
├── docs/                      # all docs (embedded into binary)
├── examples/                  # hero.yml for every supported stack
├── test/e2e/  test/chaos/     # end-to-end and fault-injection suites
└── PLAN.md README.md ARCHITECTURE.md STYLE.md RELIABILITY.md CONTRIBUTING.md SECURITY.md AGENTS.md LICENSE
```

Packages depend **downwards** only. No `utils`/`common` packages. No import cycles.

### 15.2 Dependencies (small on purpose)

| Need | Choice |
|---|---|
| CLI, logging, HTTP, embed | stdlib (`flag`, `log/slog`, `net/http`, `embed`) |
| YAML with line numbers | `gopkg.in/yaml.v3` |
| SQLite, pure Go | `modernc.org/sqlite` |
| Crypto, SSH, ACME | `golang.org/x/crypto` |
| MCP | official `github.com/modelcontextprotocol/go-sdk` |
| Markdown for docs UI | `github.com/yuin/goldmark` |

Cron parser, expression evaluator, JSON-lines RPC: written in-house, small and fully tested.
Every new dependency needs a written reason (ADR) in the PR.

### 15.3 Coding rules (`STYLE.md`)
- `gofumpt`, `go vet`, `staticcheck`, strict `golangci-lint`, `govulncheck` — all required in CI.
- No global state; dependencies passed into constructors.
- `context.Context` first on anything that blocks; every blocking call has a timeout.
- Errors wrapped with context and mapped to stable error codes at the edges. Never ignored.
- Small interfaces, defined where they're used.
- Short functions; comments explain *why*. Every package has a plain-English `doc.go`.
- Any code that changes persisted state must go through `state.Transition` and answer the
  `RELIABILITY.md` checklist in its PR.

### 15.4 Commit rules — small commits, always

These apply to every contributor, **including AI agents (Claude) building heroci**:

- **One commit = one small, logical change** that can be explained in one sentence
  (e.g. "config: reject dependency cycles in jobs"). Never commit a whole milestone or a
  whole package tree at once.
- **Aim for < ~300 changed lines per commit** (tests and generated files excluded).
  Bigger means it should be split.
- **Every commit builds and passes tests** (`go build ./... && go test ./...`), so `git bisect` always works.
- **Code and its tests go in the same commit.** Docs for a feature go with it or right after.
- **Commit as you go:** finish a piece → test → commit → next piece. Don't pile up work.
- **Message format** (Conventional Commits): `type(scope): summary` —
  types `feat`, `fix`, `refactor`, `test`, `docs`, `build`, `ci`, `chore`.
  Body explains *why* when it isn't obvious.
- **Work on a branch per milestone/feature**, merged by pull request; never push straight to `main`.
- No unrelated changes mixed into a commit (no drive-by reformatting).

---

## 16. Testing strategy

| Layer | What |
|---|---|
| Unit | Table-driven; ≥ 85% coverage on `state`, `pipeline`, `deploy`, `secrets`, `github`, `expr`, `config`. |
| Fuzz | Webhook parser, `hero.yml` parser, expression evaluator, RPC decoder, GHA converter. |
| Integration | Real git repos, real SQLite, real processes in temp dirs. |
| End-to-end | Real VMs/containers per supported OS: connect → link → push → deploy → rollback, for every provider. |
| **Chaos / fault injection** | `kill -9` the daemon and agents at **every** state transition; full disk; network cut; slow GitHub; clock jumps. Assert: no lost pushes, no half-deployed app, recovery completes. Runs nightly. |
| Upgrade | Install every previous minor release, create data, upgrade to current, verify. |
| Zero-downtime | Load test during deploys of a sample app per strategy: 0 failed requests. |
| Golden | GitHub Actions conversion on a corpus of real public workflows. |
| Docs | Every example in docs is executed in CI; link checker; every error code and config key documented. |
| MCP | Every tool tested, including permission tiers and that secrets never leak. |

heroci builds, tests and releases itself with heroci once M5 is done.

---

## 17. Roadmap

| # | Milestone | Deliverable |
|---|---|---|
| **M0** | Foundation | Repo, layout, CI, `STYLE.md`, `ARCHITECTURE.md`, `RELIABILITY.md`, ADR template, error-code package. |
| **M1** | Local engine | `hero.yml` + schema, expressions, DAG, matrix, step runner (process groups, timeouts), `hero run/validate/plan`. |
| **M2** | Reliable server core | `hero serve`: SQLite WAL, state machines, webhook inbox, queue, recovery on startup, watchdog, git mirrors, logs. Chaos tests start here. |
| **M3** | CLI ↔ server | JSON-lines RPC over SSH, `status/logs -f/run --remote/cancel/rerun/debug`, `--json` everywhere. |
| **M4** | Safe deploys | Provider interface, deploy journal, locks, health checks, auto rollback, freeze, circuit breaker; `release` + `script` providers. |
| **M5** | GitHub | App auth, checks + annotations, outbox, reconciliation loop, PR rules, badges. |
|  | *As built* | Fork PRs are refused until the sandbox exists (§10). Reconciliation compares `git ls-remote` with branches already built; GitHub's redeliver API is not used yet. Commit statuses are not sent: check runs cover them. |
| **M6** | Docs + MCP | Embedded docs web UI, `llms.txt`, search API, generated references, `hero mcp` (read + operate tiers), `hero explain`, `AGENTS.md`. |
|  | *As built* | Tiers are chosen with `hero mcp --tier`; the per-server `mcp.toml` comes with M7's config. Each tool call opens its own server connection; the audit actor is `cli/mcp (<client>)`. Not yet: `list_servers`, `server_doctor` and secret names (M7), artifacts and approvals (M8), `convert_github_actions` (M10), run-log resources, `hero mcp install`, the `--dashboard` tab and the heroci.dev static build. `hero init` writing an `AGENTS.md` into user repos waits for `hero init` (M7). |
| **M7** | Install, secrets, upgrades | `hero connect`, systemd hardening, encrypted secrets + masking, self-upgrade with rollback, schema migrations, backup/restore, `doctor`, `support-bundle`. **→ v0.1.0 public beta.** |
|  | *As built* | Secrets use AES-256-GCM from the standard library instead of XChaCha20 (ADR 0006), one key file per server, sealed per repo and name; masking covers raw, base64 and URL-escaped forms. Backups are `.tar.gz` (gzip, standard library) rather than zstd, keys only with `--include-keys`; `hero serve` also snapshots the database daily (last 7). `hero upgrade` trusts only releases whose `SHA256SUMS` verifies against the Ed25519 key built in at release time (`.github/workflows/release.yml`), and rolls back binary and database on a failed start. `hero connect` needs Linux with systemd and sudo; it uploads the CLI's own binary when the platforms match. MCP gained `server_doctor` and `list_secret_names`. Not yet: `hero init`, `mcp.toml` and `list_servers`, deploy crash recovery with secrets (a recovered rollback runs without them), and the v0.1.0 tag, which waits for the release key to be set up. |
| M8 | Parity I | Agents (mTLS), labels, services, containers, artifacts, cache, step skipping, concurrency groups, schedules, manual inputs, approvals. |
|  | *As built* | Part 1 (PR #9): step skipping (`inputs:`; fingerprints per checkout locally, per repository on the server), concurrency groups (in memory, newest waiting run wins, a waiting run holds its worker), manual inputs (`on.manual.inputs`, `--input`, `HERO_INPUT_*`, `inputs.*` in `if:`), schedules (five-field cron in UTC, default branch, a missed time runs once, looking back a week), cache (key files + paths, 7 days unused) and artifacts (`when`, `retention`, `hero artifacts`). Pull request runs use caches and skips but never save them. Part 2 (PR #10): deploy approvals (`approval: required`, decided once, kept across retries, `hero approve/reject`, agents can only list them) and job `container:`/`services:` through the docker or podman CLI. Part 3: build agents: HTTPS with mutual TLS on `agents.listen`, the server's own CA, one-time join tokens (hashed), 24 h certificates renewed by the agent, the DB checked on every request so revoking is instant, server-owned labels, `runs_on` matched against the server's labels first, long-poll claims, 5 s heartbeats, a job lost after 60 s of silence, artifacts sent back. Not yet: agent tasks surviving a server restart (the run is retried instead), caches and step skipping on agents, several jobs at once per agent. |
|  | *As built (VPS)* | `hero app allow <service> --to <dir>` (`internal/apps`, run once by an administrator) makes the `release` provider work under the sandboxed unit: a `ReadWritePaths=` drop-in, the folder owned by hero with the app's group (setgid), and a socket unit, only for hero, whose service restarts that one app as root. Chosen over polkit (Ubuntu 22.04's cannot limit a rule to one service) and over loosening the sandbox, which builds share. CI's `systemd` job tests it with the real unit. |
|  | *As built (VPS proxies)* | `hero proxy allow <name> --type nginx\|haproxy\|traefik` installs a socket and a root helper for one upstream. heroci sends only slot, address and weight; the helper validates them, writes the file, tests and reloads. heroci never gets the proxy's folder, since a proxy configuration written by a build would amount to root. |
| M9 | All backends | `docker`, `compose`, `kubernetes`, `ssh`, `nomad`, external providers; blue-green, rolling, canary; reverse-proxy adapters. |
|  | *As built (part 1)* | Providers `ssh` (release-style on other hosts: packed once, unpacked everywhere, switched `batch` hosts at a time with a per-host `check`, every host rolled back at once on failure; strict host keys, BatchMode), `docker` (an image per release `<image>:<id>`, container replaced (recreate), earlier image kept for rollback, secrets by name only), `compose` (each release's compose files kept in `<data_dir>/deploys/<repo>/<env>/`, `up` with them for activate and rollback) and `kubernetes` (manifests or Kustomize rendered once, only `${HERO_RELEASE}`/`${HERO_SHA}` replaced, server-side dry run in prepare, apply + `rollout status`, rollback applies the saved manifest). Providers run argv commands, never shell strings built from hero.yml. |
|  | *As built (part 2)* | `helm` (dry run in prepare, `upgrade --install --wait`, each release's helm revision kept, rollback is `helm rollback <rev>`), `nomad` (job file filled in and kept per release, `job validate`, `job run`), `plugin` (`hero-provider-<name>` per call with a JSON request on stdin, protocol 1; stderr to the log, optional JSON answer on stdout, exit status decides). Strategies `blue_green` and `canary` for providers that can run a release in a slot (docker: `<name>-<slot>` containers; script: `HERO_SLOT`/`HERO_UPSTREAM`): start in the idle slot, health check aimed at the slot (`${HERO_UPSTREAM}`), then move the traffic (canary: weighted steps, each watched for `step_time`); rollback is a proxy switch to the slot still running the last good release. Proxy adapters in `internal/proxy`: Caddy (admin API, the user's `@id` handler), nginx, HAProxy and Traefik (a file heroci owns, written atomically, checked and reloaded, restored on failure). `rolling` is the ssh provider's `batch`; `recreate` is docker's default. Not yet: cloud providers (§8.2 "later"), strategies for release/ssh/compose/kubernetes (use kubernetes' own rollouts), saved deploy files in backups. |
| M10 | Migration | `hero migrate github-actions`, shadow mode, `hero compare`, migration guides. **→ v1.0.0** (stability + support promises start). |
|  | *As built (part 1)* | `hero migrate github-actions` (`internal/migrate`) writes **one** `hero.yml`, since heroci reads no `.hero/*.yml`: several workflows are merged, `on:` is the union of their triggers, and each job gets an `if:` keeping it to its workflow's events (and branches, when they are plain names); clashing job IDs become `<workflow>-<job>`. Converted: triggers, env (expressions become `export` lines, as heroci does not expand `env:`), workflow concurrency, `if:` (translated into heroci's expressions, or `if: false` when it cannot be), runners → OS/arch labels, timeouts, continue-on-error, matrices of plain values, containers, services (`--health-cmd`), checkout (dropped), setup-* (a container image), cache, upload-artifact, bash-only scripts (wrapped in `bash -c`). Anything else becomes a failing step or a report item with a link to `docs/migrate.md`; the output is checked with `config.Parse`. MCP: `convert_github_actions` (preview) and the `migrate_github_actions` prompt. Found on the way: the server does not apply `paths:` filters and does not start runs for `on.tag`; the converter reports both. |
|  | *As built (part 2)* | Shadow mode is a per-repository `shadow: true` in server.yml: runs happen on every push and pull request, but never deploy and never report to GitHub (chosen over posting differently named checks, which could still confuse reviewers). `hero compare` (`runs.compare`) takes the newest heroci run of each recent commit and the GitHub Actions jobs on it, read as check runs of the `github-actions` app through the Checks API (no new GitHub App permission), and says whether they agree; MCP `compare_with_github_actions`. The v1.0.0 tag waits for the release signing key (M7). |
|  | *As built (parity gaps)* | Closed the gaps the converter reported. `paths:` (pushes compare with the push's `before` commit, kept on the run; pull requests with the merge base of their base branch; `!` patterns leave files out, so `paths-ignore` converts to `["**", "!…"]`; when the changes cannot be listed the run goes ahead). Tag pushes start runs with event `tag` (`HERO_TAG`, `tag` in `if:`, `HERO_BRANCH` empty, `HERO_REF` either). Matrix `include`/`exclude` as on GitHub, inside `matrix:`. Job outputs: steps write `$HERO_OUTPUT` in `$GITHUB_OUTPUT`'s format, needing jobs read `HERO_NEEDS_<JOB>_<NAME>` and `needs.<job>.outputs.<name>` (unwritten outputs of needed jobs read as `''`); agents send them back with their result. Outputs are not declared in hero.yml, unlike PLAN §6's sketch: whatever the steps write is the job's output. Still not: `branches-ignore`, `tags-ignore`, `steps.<id>.outputs`. |
| M11 | Parity II | Marketplace actions compatibility layer, OIDC issuer, `workflow_run`. Done. (Windows agents were planned here and dropped on 2026-12-20: heroci supports Linux and macOS only.) |
|  | *As built (part 1)* | `workflow_run` → `on.after`. With one hero.yml per repository, "another pipeline" means another repository on the same server: `on.after: [{repo, branches, status}]` runs the default branch with event `after`. A follower loop (like the scheduler) keeps a per-repository cursor over `run_transitions` ids, which grow in commit order, moved in the same transaction that queues the run; runs record their `parent_run`, and chains stop at three levels as on GitHub. Several matching runs in one check start one run. The converter turns `workflow_run` between converted workflows into `needs:` on the other workflow's jobs, with its triggers, `conclusion` as `success()`/`failure()`, and `always()` for jobs without `if:`. |
|  | *As built (part 2)* | Marketplace actions (`internal/actions`): a step `uses: owner/repo[/path]@version`, `./path` or `docker://image`, with `with:` and an `id`. Fetched with git (`init` + shallow `fetch` of the version) into `<actions dir>/<owner>/<repo>/<sha>` on the machine that runs the job (server data dir, agent dir, or the user cache dir for `hero run`), renamed into place so a folder is complete or absent; the log names the commit. **Pinning is advised, not enforced**: refusing tags would break most converted workflows. Composite, Node (`pre`/`main`/`post`, state between them) and Docker actions (Dockerfile built with the engine's layer cache, or `docker://`; `/github/*` paths; run as heroci's uid, not root, so workspace cleanup cannot fail) run through a `Host` the runner implements, so they run in the job's container when it has one (the actions dir is mounted). GitHub's runtime: `INPUT_*`, `GITHUB_*`/`RUNNER_*` variables, `$GITHUB_OUTPUT/ENV/PATH/STATE/STEP_SUMMARY`, workflow commands (`::add-mask::` feeds the log masker). `${{ }}` in actions' files and `with:` is a GitHub expression evaluator of its own (contexts github, runner, env, inputs, steps, secrets, matrix, needs, job; no `hashFiles`, `vars`, object filters). **Sandboxing**: action processes never get the job's secrets in their environment; secrets reach an action only through `${{ secrets.X }}` in `with:`/`env:`, and only ones the job lists. Also built: step outputs for any step with an `id` (`steps.<id>.outputs`, `HERO_STEPS_<ID>_<NAME>`; a `run:` step's are what it appended to `$HERO_OUTPUT`). Converter: actions without a heroci setting stay `uses:` steps, a per-run `GITHUB_TOKEN` input is dropped, job outputs from any step output are copied by a last step. Not done: `github.token` (heroci has no per-run token; a `GITHUB_TOKEN` job secret stands in), actions that need GitHub's services (artifacts, cache), private actions, Node `pre` at job start. |
|  | *As built (part 3)* | OIDC issuer (`internal/oidc`, standard library only): server.yml `oidc: { issuer: https://host }` (https, no path) makes an RSA-2048 key at `<data_dir>/oidc/signing-key.pem` (temp file, fsync, rename; never in backups: a lost key just means a new one, as clouds fetch the JWKS) and serves `/.well-known/openid-configuration`, `/.well-known/jwks` and `/oidc/token` on the public listener. Tokens are RS256 JWTs valid 10 minutes, with **GitHub's claim names and `sub` format**, so trust policies carry over. A job opts in with `id_token: true`; the runner's `IDToken` hook (worker) grants it an in-memory request token for its life and revokes it when it ends (24 h backstop; a restart forgets all grants). Jobs get GitHub's `ACTIONS_ID_TOKEN_REQUEST_URL/TOKEN` (and `HERO_OIDC_*`), so actions that log in to clouds work as they are; agents get them in the task (`agentapi.Task.Env`) and reach the issuer URL. Shadow runs get none (shadow mode never deploys). The converter maps `permissions: id-token: write`. Not done: key rotation command, tokens for deploys (`deploy:` runs on the server), custom claims. |
| M12 | Cloud providers (**on hold** since 2026-12-20) | AWS, GCP, Azure, Fly, Cloudflare, Render, Railway, DigitalOcean. The owner wants plain VPS deploys (`release`, `ssh`, `docker`, `compose`, `script`) to be the focus for now. Only part 1 is built. |
|  | *As built (part 1)* | `cloud_run` and `ecs`, through the `gcloud` and `aws` commands, on services that already exist: heroci changes the image and what is live, never the service's other settings. `image:` must contain `${HERO_SHA}`, since a moving tag would make a rollback run the broken image. Cloud Run: a revision per release made with `--no-traffic`, then traffic moves to it and back. ECS: the live task definition re-registered with the new image, its ARN kept per release; after `wait services-stable` the live task definition is compared, as ECS's circuit breaker may have gone back by itself. Tested with fake commands only. Parts not started: (2) keyless logins for `deploy:` with ID tokens from the OIDC issuer, (3) Lambda and Azure, (4) Fly.io and Cloudflare, (5) Render, Railway and DigitalOcean. Elastic Beanstalk only if asked for. |
| M13 | Visibility | Notifications (Slack, Discord, email, webhook) and the read-only dashboard (§12.1). |
|  | *As built* | **Notifications** (`internal/notify`): `notify:` in server.yml names channels of type slack, discord, webhook (optionally HMAC-signed) or email (standard library SMTP, TLS required except to this machine), each with optional `events` and `repos`; URLs and passwords only in private files. Events (`run_failed`, `run_recovered`, `deploy_succeeded/failed/rolled_back/skipped`, `approval_waiting`) are rows written in the transaction of the change they describe (migration 0013), then one outbox row per channel. Each channel has its own loop; every failure is retried for a day, also ones that look permanent, so a fixed URL still gets the day's messages. A failed deploy sends its own event, not also `run_failed`. Shadow repositories send nothing. `hero notify`, `hero notify test`, and a doctor check. **Dashboard** (`internal/dashboard`): server-rendered pages under `/dashboard` of the local docs server, reading over the CLI's connection; read-only; a per-start key in the URL, then a cookie, keeps out other users of the computer. Nothing is served by `hero serve`. Not tried against real Slack, Discord or mail servers. |
| Future | Metrics | Prometheus/OpenTelemetry output. Moved out of M13 by the owner on 2026-12-20: not needed for now. |

---

## 18. Defaults chosen (tell me if you want any changed)

- Project `heroci`, binary `hero`.
- One server to start (controller runs jobs itself); extra agents optional.
- YAML config with JSON Schema.
- Control over SSH; agents over mTLS; webhook is the only public endpoint.
- GitHub App recommended, fine-grained PAT as alternative.
- MCP read-only by default; production actions need separate opt-in + human approval.
- Apache-2.0 license.
- Controller on Linux (systemd); agents and CLI on Linux and macOS. Windows is not supported.

## 19. Success criteria

**v0.1.0 (beta)**
- Fresh server → first green deploy in **under 5 minutes** using only the README.
- Cached app: push → live in **under 15 s**.
- Chaos suite: `kill -9` at every state transition → zero lost pushes, zero half-deployed apps.
- Failing health check → automatic rollback, every time.
- An AI agent with only `hero mcp` and `hero docs` can set up a new repo and diagnose a failing run.

**v1.0.0**
- Every "v1" row in the parity table (§7) done and documented.
- All built-in providers pass e2e + zero-downtime tests on every supported OS.
- Upgrade tested from every earlier release; `hero migrate github-actions` converts ≥ 90% of a
  real-world workflow corpus without manual edits.
