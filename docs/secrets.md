# Secrets

Builds and deploys often need values nobody should see: database URLs, API tokens, signing
keys. heroci stores them **encrypted on the server**, gives each one only to the jobs and
deploys that ask for it, and hides it as `***` in every log.

## 1. Create the key (once per server)

```bash
sudo hero keygen /etc/hero/secrets.key
sudo chown hero: /etc/hero/secrets.key
sudo systemctl restart hero
```

The key encrypts every secret (AES-256-GCM). It is a separate file on purpose: a copy of the
database alone, such as a backup, reveals nothing.

> **Keep a copy of the key somewhere safe**, apart from your backups. Without it, the stored
> secrets cannot be read, and you have to set them again.

The key must be readable only by its owner (`chmod 600`); `hero serve` refuses to start with
one that others can read. To keep it in another place, set `secrets_key_file` in `server.yml`.

**With systemd credentials** the key can stay readable only by root on disk: add
`LoadCredential=secrets.key:/etc/hero/secrets.key` to the `[Service]` section
(`systemctl edit hero`). heroci finds it there by itself.

## 2. Set secrets from your computer

```bash
hero secrets set DATABASE_URL < database-url.txt
echo -n "$STRIPE_KEY" | hero secrets set STRIPE_KEY
hero secrets set SIGNING_KEY            # paste, then Enter and Ctrl-D
hero secrets                            # list: names, when, by whom — never values
hero secrets rm STRIPE_KEY
```

The repository comes from your checkout's `origin` remote; pass `--repo owner/name` to choose
another. Values are read from stdin, never from the command line, where other users could see
them in `ps` and your shell would keep them in its history. One trailing newline is dropped.
No command, and no MCP tool, ever shows a value again.

## 3. Use them in hero.yml

```yaml
jobs:
  integration:
    secrets: [DATABASE_URL]          # every step of this job gets $DATABASE_URL
    steps:
      - run: go test -tags integration ./...

deploy:
  production:
    provider: release
    secrets: [DATABASE_URL, STRIPE_KEY]   # migrate, restart and health commands get them
    migrate: ./app migrate
```

- A job or deploy gets **only** the secrets it lists.
- A listed secret that is not set fails the job before its first step (`HERO-E6002`).
- A name may not also be set in `env:`, and names starting with `HERO_` are reserved.
- Pull request runs from forks never run, so they never see secrets. Pull requests from
  branches of the same repository do get them, as on GitHub: only people with push access
  can open those.

**`hero run` on your computer** takes the values from your own environment, so
`DATABASE_URL=... hero run` works, and masks them in the output too.

## Masking

Each value is replaced by `***` in run logs — also when printed base64-encoded (standard or
URL alphabet) or URL-escaped. A value of several lines (a PEM key) is masked line by line.
Values shorter than 4 characters are not masked: they would hide every `on` or `1` in a log.

Masking is a safety net, not a guarantee: a build that transforms a value (reverses it,
hashes it, prints one character at a time) can still reveal it. Treat anything that can
change your pipeline as able to read its secrets.
