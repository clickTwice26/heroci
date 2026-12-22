# heroci

**Fast, reliable, self-hosted CI/CD and deploys — in one Go binary.**

heroci runs on your own server, listens to GitHub, builds and tests your code on warm machines,
and deploys it safely with automatic rollback. You control it from your laptop with the same
`hero` binary — or let an AI agent do it through the built-in MCP server.

> **Status: early development.** Done: M0 (foundation), M1 (local pipeline engine), M2
> (reliable server core), M3 (CLI ↔ server over SSH), M4 (safe deploys), M5 (GitHub checks),
> M6 (docs and MCP for AI agents) and M7 (install, secrets, backups, upgrades). M8 (GitHub
> Actions parity) is done: step skipping, concurrency groups, manual inputs, schedules,
> cache, artifacts, deploy approvals, job containers and services, and build agents
> (mTLS, runs_on labels). M9 (every backend) is done: ssh, docker, compose, kubernetes,
> helm, nomad and plugin deploys, and zero-downtime blue-green and canary rollouts through
> Caddy, nginx, HAProxy or Traefik. M10 (migration) is done: `hero migrate github-actions`
> converts workflows into hero.yml with a report of what needs a person, shadow mode runs
> heroci next to GitHub Actions without deploying, and `hero compare` shows both side by side.
> M11 (parity II) is done: `on.after` runs a pipeline after another repository's runs,
> steps can `uses:` GitHub Actions' composite, Node and Docker actions, and jobs can log in
> to AWS, Google Cloud or Azure without stored keys (heroci is an OIDC issuer).
> M13 (visibility) is done: notifications in Slack, Discord, email or a webhook, and a
> read-only dashboard on your own computer.
> The focus now is deploys to your own servers (any VPS). M12 (cloud providers) is on hold
> after Google Cloud Run and Amazon ECS.
> heroci supports Linux and macOS. Nothing here is ready for production yet. See [PLAN.md](PLAN.md) for the full design and roadmap.

## Why

GitHub Actions spends most of its time waiting for runners, reinstalling dependencies,
cloning repositories and moving artifacts around. heroci keeps everything warm and local:

- jobs start in milliseconds on machines you already own,
- caches are local folders, not network uploads,
- independent jobs run in parallel and unchanged steps are skipped,
- deploys switch atomically and roll back by themselves when a health check fails.

## Try the local engine

```bash
make build
./bin/hero validate        # check hero.yml
./bin/hero plan            # show what would run, in which order
./bin/hero run             # run the pipeline on this machine
```

A minimal `hero.yml`:

```yaml
version: 1

jobs:
  test:
    steps:
      - run: go test ./...

  build:
    needs: [test]
    steps:
      - run: go build -o bin/app ./cmd/app
```

## Run the server

`hero serve` builds every push GitHub sends it, and survives crashes without losing a push.
Set a Linux server up from your computer in one command, which shows each step first:

```bash
hero connect you@ci.example.com
```

See [docs/server.md](docs/server.md). Then watch and control it from your computer over SSH:

```bash
export HERO_SERVER=you@ci.example.com
hero status            # recent runs
hero logs -f 42        # follow a run live
hero run --remote      # build this branch on the server
hero rerun 42          # run a commit again
hero cancel 42
```

See [docs/cli.md](docs/cli.md).

Secrets are stored encrypted on the server and shown as `***` in every log
([docs/secrets.md](docs/secrets.md)). `hero backup`, `hero restore`, `hero doctor` and
`hero support-bundle` keep the server safe and healthy ([docs/backup.md](docs/backup.md)), and
`hero upgrade` installs signed releases, rolling back by itself if one does not start
([docs/upgrade.md](docs/upgrade.md)).

With a GitHub App, every run shows up as a `heroci` check on its commit and pull request,
failing lines are marked in the diff, and a badge is one line of markdown away. See
[docs/github.md](docs/github.md). To hear about failures and deploys in Slack,
Discord or by email, see [docs/notifications.md](docs/notifications.md). `hero docs --dashboard`
shows runs, live logs and deploys in your browser, read-only and over SSH
([docs/dashboard.md](docs/dashboard.md)).

## Deploy

Add a `deploy:` section and passing runs go live: copied into a new release, migrated,
switched atomically, health-checked, and rolled back by themselves if the check fails.

```yaml
deploy:
  production:
    when: "branch == 'main'"
    provider: release
    files: [bin/app]
    to: /srv/app
    restart: sudo systemctl restart app
    health: { url: http://127.0.0.1:8080/healthz }
```

```bash
hero envs                          # what is live where
hero freeze production --reason "launch day"
```

See [docs/deploy.md](docs/deploy.md).

## Docs and AI agents

```bash
hero docs                          # all docs in your browser, offline, for this exact version
hero docs --search "rollback"      # or in the terminal
claude mcp add heroci -- hero mcp --server hero@ci.example.com
```

`hero mcp` lets an AI agent search the docs, validate `hero.yml`, read runs and logs and, if
you allow it, rerun or cancel. See [docs/agents.md](docs/agents.md).

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md) and [STYLE.md](STYLE.md). Readability and reliability
come first; commits stay small.

## License

[Apache-2.0](LICENSE)
