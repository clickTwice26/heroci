# Controlling the server from your computer

The `hero` binary on your computer talks to `hero serve` over SSH, the way `git` talks to
a remote: it runs `ssh <server> hero rpc`, which connects to the daemon's socket. No
extra port is opened, and your existing SSH keys, agent and `~/.ssh/config` are used.

## 1. Give your SSH account access (on the server)

Whoever can reach the daemon's socket can see, cancel and start runs. Pick one:

**A. Your own login (simplest).** Add your user to the `hero` group:

```bash
sudo usermod -aG hero alice      # log out and in again for it to apply
```

**B. A key that can do nothing else.** Let the `hero` user accept one key, locked to
`hero rpc`, so it cannot open a shell or forward ports. sshd runs forced commands with the
user's shell, so `hero` needs `/bin/sh` instead of `nologin`:

```bash
sudo usermod --shell /bin/sh hero
sudo install -d -o hero -g hero -m 0700 /var/lib/hero/.ssh
echo 'restrict,command="/usr/local/bin/hero rpc" ssh-ed25519 AAAA... alice@laptop' \
  | sudo -u hero tee -a /var/lib/hero/.ssh/authorized_keys
```

Check that it works without a password prompt; the CLI never stops to ask for one:

```bash
ssh alice@ci.example.com hero version
```

## 2. Tell the CLI where the server is

Pass `--server` to each command, or set it once:

```bash
export HERO_SERVER=alice@ci.example.com     # or an alias from ~/.ssh/config
```

On the server itself you can skip SSH: `HERO_SERVER=unix:/var/lib/hero/hero.sock`.

## Commands

| Command | What it does |
|---|---|
| `hero status` | Recent runs: number, state, repository, branch, commit, age, duration. `--repo owner/name`, `--limit n`. |
| `hero status <run>` | One run and its full history: every state change, who made it and why. |
| `hero logs <run>` | The run's log, every attempt. `--attempt n` for one attempt. |
| `hero logs -f <run>` | Follows the log live until the run ends; exits 1 if it did not succeed. |
| `hero run --remote` | Runs the current branch on the server, at the commit the server sees for it, and follows the log. `--repo`, `--branch` to choose. |
| `hero rerun <run>` | Runs the same commit again as a new run. `-f` follows it. |
| `hero cancel <run>` | Cancels a queued or running run. Running steps get a short grace period to stop. |
| `hero deploys` | Recent deploys and why each failed or was skipped. `--repo`, `--env`, `--limit`. |
| `hero envs` | What is live in each environment, and whether it is frozen. |
| `hero freeze <env>` | Stops all deploys to the environment. `--reason`, `--repo` (default: the origin remote). |
| `hero unfreeze <env>` | Allows deploys again, and resumes automatic deploys paused after repeated failures. |

Every command takes `--json`. `logs -f --json` prints one JSON object per line.

`hero run --remote` builds what the server has, so push first. If your checkout is at a
different commit, it tells you. Ctrl-C stops watching, not the run: use `hero cancel`.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Done (for `-f`: the run succeeded or was skipped) |
| 1 | Failed: the server reported an error, could not be reached, or the followed run failed or was cancelled |
| 2 | Wrong usage: a missing run number, an unknown flag |

## Troubleshooting

| Error | Cause |
|---|---|
| `HERO-E4001` with `Permission denied (publickey)` | SSH does not accept your key. Try `ssh <server>` by hand. |
| `HERO-E4001` with `connect to hero serve at ...` | SSH works, but the daemon is not running or your account cannot use its socket (step 1). |
| `HERO-E4002` / `HERO-E4003` | The CLI and server run incompatible versions. Compare `hero version` on both. |

`hero explain <code>` describes any error code.
