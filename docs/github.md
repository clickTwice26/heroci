# GitHub: checks, pull requests and badges

`hero serve` can show every run on GitHub as a **check run** named `heroci`, next to the
commit and in pull requests, with failing lines marked in the diff. Builds work without
this; it only adds what GitHub shows.

## 1. Give heroci a way to sign in

**A GitHub App (recommended).** Tokens last one hour and can only touch the repositories
the App is installed on.

1. GitHub → **Settings → Developer settings → GitHub Apps → New GitHub App**.
2. Untick **Webhook → Active**: heroci gets webhooks from the repository's own webhook.
3. **Repository permissions:** *Checks: Read and write*, *Contents: Read-only*,
   *Metadata: Read-only*.
4. Create it, note its **App ID**, and **generate a private key** (a `.pem` file).
5. **Install App** on the repositories heroci builds.

```bash
sudo install -o hero -g hero -m 600 my-app.private-key.pem /etc/hero/github-app.pem
```

**Or a token.** A fine-grained personal access token with *Checks: Read and write* on the
repositories. It is simpler, but it acts as you and lasts as long as you let it.

```bash
echo 'github_pat_...' | sudo -u hero tee /etc/hero/github-token >/dev/null
sudo chmod 600 /etc/hero/github-token
```

## 2. Add a `github` section to server.yml

```yaml
github:
  app_id: 123456
  private_key_file: /etc/hero/github-app.pem
  # or: token_file: /etc/hero/github-token
  # api_url: https://ghe.example.com/api/v3   # GitHub Enterprise Server

repos:
  acme/app:
    clone_url: https://github.com/acme/app.git
    webhook_secret_file: /etc/hero/acme-app.secret
    report: true      # default when github is set; false to keep a repository quiet
    badge: false      # see below
    shadow: false     # true: run, but never deploy or report; see "Migrating from GitHub Actions"
```

Key and token files must be readable only by their owner (`chmod 600`), or heroci refuses
to start.

## What GitHub shows

| Run | Check |
|---|---|
| queued | queued |
| running, or interrupted and waiting to be retried | in progress |
| success | ✓ success |
| failed | ✗ failure, with annotations and the end of the log |
| cancelled | cancelled |
| skipped (`hero.yml` did not ask for it) | skipped |

**Annotations.** Lines like `path/file.go:12:5: message` in a failed run's log (Go, gcc,
rustc, tsc, eslint's unix format, and most other tools) are marked on that line of the
file, up to 50 per run. Lines that start with `warning` become warnings.

**Reliability.** Every change of a run's state is written, in the same database
transaction, to an outbox. A reporter delivers it to GitHub in the background, sending the
run's *current* state, so a retry never shows an old one. If GitHub is down or limits
heroci, delivery is retried with growing pauses (up to 30 minutes apart) for a day; a run
is never slowed down or failed because GitHub did not answer.

**Require it before merging:** repository → Settings → Branches → branch protection rule →
*Require status checks to pass* → `heroci`.

## Pull requests

Add the `pull_request` event to the repository's webhook (or choose *Send me everything*),
and ask for it in `hero.yml`:

```yaml
on:
  push: { branches: [main] }
  pull_request: { branches: [main] }   # pull requests that merge into main
```

As on GitHub, `branches` matches the branch the pull request merges **into**. A run starts
when a pull request is opened, reopened or gets new commits. Its log and `hero status` show
`pull_request` with the head branch.

Two rules protect the server and production:

- **Pull requests from forks are not built.** Their code comes from someone who cannot
  push to the repository, and heroci does not yet have a sandbox to run it in.
- **Pull request runs never deploy**, whatever the `deploy:` section says.

## Never missing a push

Every `reconcile_every` (default `5m`), heroci asks git for each repository's branch heads
(`git ls-remote`). If a branch it has built before points at a commit it has never seen
(the webhook was lost, or the server was down), it queues that run. A push found both
this way and by its late webhook runs once. Branches heroci has never built are not
checked, so adding a repository does not build all its old branches.

## Status badge

Badges are public, so each repository opts in with `badge: true`. Then:

```markdown
![heroci](https://ci.example.com/badge/acme/app.svg)
![heroci](https://ci.example.com/badge/acme/app.svg?branch=release)
```

It shows the newest finished push run of the branch (`main` by default): `passing`,
`failing`, `cancelled` or `unknown`. Every other badge URL answers `404`, without saying
whether the repository exists.

## When something is wrong

| Symptom | Cause |
|---|---|
| `HERO-E5001` in the log | The App is not installed on the repository, or `app_id` or the key is wrong. |
| `HERO-E5002` / `GitHub report given up` | GitHub refused a request permanently: usually a missing *Checks: write* permission. |
| No check, no error | `report: false`, or no `github` section. |
| Pull request not built | A fork, or `on.pull_request.branches` does not list its base branch (`hero status <run>` says why). |
