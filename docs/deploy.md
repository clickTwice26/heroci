# Deploys

After a run's jobs pass, `hero serve` can put the commit live. The `deploy:` section of
`hero.yml` says where and how. Every deploy runs the same steps, and a deploy that breaks
the service goes back to the last good release by itself.

```
prepare ──▶ migrate ──▶ activate ──▶ verify ──▶ success
   │           │            │           │
   └───────────┴─▶ failed   └───────────┴─▶ rollback to the last good release
     (nothing changed)        (users may have seen it)
```

## Example

```yaml
deploy:
  production:
    needs: [build]                      # default: every job must succeed
    when: "branch == 'main'"            # event, branch and sha are available
    provider: release
    files: [dist/app, migrations/]      # copied from the checkout into the release
    to: /srv/myapp
    migrate: ./dist/app migrate         # runs inside the new release, before the switch
    restart: hero app restart myapp     # after `sudo hero app allow`, see below
    health: { url: http://127.0.0.1:8080/healthz, timeout: 60s, stable_for: 10s }
    keep: 5                             # releases kept on disk (default 5)
    timeout: 30m                        # the whole deploy (default 30m)
```

Several environments deploy one after another in name order. The first one that fails
fails the run, and the rest are not deployed: production never gets what staging rejected.

## Providers

### `release`: atomic releases on this server

Each deploy copies `files` into `<to>/releases/<id>`, where the ID is the deploy number and
short SHA (`00000042-abc1234`), so releases sort by age. Activating renames a symlink over
`<to>/current` in one step, then runs `restart` with `HERO_RELEASE` set. Point your service
at `<to>/current`:

```ini
# /etc/systemd/system/myapp.service
ExecStart=/srv/myapp/current/dist/app
```

`hero serve` runs locked down: it writes only to its own data folder, and `sudo` does not
work in it. Once per app, after installing the app's service, let heroci deploy it:

```bash
sudo hero app allow myapp --to /srv/myapp
```

- **The folder** is created for heroci to write. Your app's group can read it (the group
  its service runs as, or `--group`); other users cannot.
- **The restart:** `restart: hero app restart myapp` restarts that service and nothing else.
  It waits for systemd, and fails the deploy if the service does not start.
- The first time, heroci itself restarts to see the folder. Running jobs get
  `shutdown_grace` to finish.
- Your builds run as the same `hero` user, so they can write to the folder and restart the
  app too. Give heroci only repositories you trust with that.
- To take it back, remove `hero.service.d/app-myapp.conf` and `hero-restart-myapp*` from
  `/etc/systemd/system`, run `systemctl daemon-reload`, and restart `hero`.

Files must stay inside the repository, and the copy refuses symlinks that point outside
it, so a commit cannot make heroci read `/etc/shadow`.

### `ssh`: releases on other hosts

The `release` provider on one or more other machines. heroci uses the `ssh` command of
the server's `hero` user, with its keys.

```yaml
deploy:
  production:
    provider: ssh
    files: [dist/app]
    to: /srv/myapp
    restart: sudo systemctl restart myapp
    ssh:
      hosts: [deploy@web1.example.com, deploy@web2.example.com:2222]
      batch: 1                                   # rolling: one host at a time
      check: curl -fsS http://127.0.0.1:8080/health
      check_timeout: 60s
```

- **Prepare:** the files are packed once and unpacked on every host, into
  `<to>/releases/<id>`. Nothing changes for users yet.
- **Activate:** hosts are switched `batch` at a time (default: all at once). On each host,
  the `current` symlink is renamed into place and `restart` runs. Then `check` runs in
  `current` until it passes.
- **Rollback:** if a host's check fails, the switch stops there, and every host returns to
  the last good release at once. Hosts not reached yet never changed.
- `migrate` runs once, on the heroci server, in the checkout.
- Add every host to the `hero` user's `known_hosts` first (`ssh-keyscan`). heroci never
  accepts an unknown host key and never asks for a password.
- Hosts need a POSIX shell and a GNU, BusyBox or BSD `mv` (Linux, the BSDs and macOS).

### `docker`: one container

Builds an image per release and replaces the container:

```yaml
deploy:
  production:
    provider: docker
    secrets: [DATABASE_URL]          # passed into the container
    docker:
      name: web
      image: ghcr.io/acme/web        # default hero/<name>
      context: .                     # build context; dockerfile defaults to <context>/Dockerfile
      ports: ["127.0.0.1:8080:8080"]
      env: { MODE: production }
      volumes: ["/srv/web-data:/data"]
    health: { url: http://127.0.0.1:8080/health }
```

- Each release is built as `<image>:<release id>`. Rolling back runs the earlier image,
  so it needs no rebuild.
- Activate removes the container and starts a new one with the same name. Users see a
  short gap while it starts. For zero downtime, add a `blue_green` or `canary`
  [strategy](#zero-downtime-blue_green-and-canary).
- Secret values go to the container through the environment, never on the command line.
- Images older than `keep` releases are removed; the last good one is always kept.
- Uses `docker`, or `podman` when that is what is installed (or `HERO_CONTAINER_ENGINE`).

### `compose`: a compose stack

```yaml
deploy:
  production:
    provider: compose
    compose:
      project: shop
      files: [deploy/compose.yaml]   # default compose.yaml
```

```yaml
# deploy/compose.yaml
services:
  web:
    build: ..
    image: shop-web:${HERO_RELEASE}  # one image per release
```

- **Prepare:** keeps a copy of the compose files for this release in the server's data
  folder, then runs `compose build` in the checkout.
- **Activate:** `compose up --detach --remove-orphans` with this release's files.
- **Rollback:** the same, with the last good release's saved files and images.
- The files get `HERO_RELEASE`, `HERO_SHA` and the deploy's secrets as variables.
- Use absolute paths for bind mounts: `up` runs from the saved copy, not the checkout.

### `kubernetes`: kubectl

```yaml
deploy:
  production:
    provider: kubernetes
    kubernetes:
      manifests: [k8s/]              # files or folders; or: kustomize: k8s/overlays/prod
      namespace: shop
      context: prod-cluster          # default: the current kubeconfig context
      wait: [deployment/web]         # default: every Deployment, StatefulSet and DaemonSet
      wait_timeout: 5m
```

- **Prepare:** renders the manifests (Kustomize too), replaces `${HERO_RELEASE}` and
  `${HERO_SHA}` (nothing else), keeps the result, and has the cluster check it with a
  server-side dry run.
- **Activate:** `kubectl apply`, then `kubectl rollout status` for each workload.
- **Rollback:** applies the last good release's saved manifest and waits again. Objects
  that only the failed release added stay; remove them by hand if needed.
- kubectl runs as the `hero` user, with its kubeconfig. Give it a service account that can
  change only this app's namespace.

### `helm`: a chart

```yaml
deploy:
  production:
    provider: helm
    helm:
      chart: charts/web              # a folder in the repository, repo/name, or oci://...
      version: 1.4.0                 # for a chart from a repository
      release: web
      namespace: shop
      values: [deploy/production.yaml]
      set: { image.tag: "${HERO_RELEASE}" }
      timeout: 5m
```

- **Prepare:** `helm upgrade --install --dry-run`: helm renders the chart and the cluster
  checks it. Nothing changes.
- **Activate:** `helm upgrade --install --wait`. heroci keeps the helm revision this release
  became.
- **Rollback:** `helm rollback <revision> --wait`, to the last good release's revision.
- `hero.release` and `hero.sha` are always set. In `set:` values, `${HERO_RELEASE}` and
  `${HERO_SHA}` are replaced.
- Chart dependencies are not fetched: commit `charts/` or run `helm dependency build` in
  a job first.

### `nomad`: a Nomad job

```yaml
deploy:
  production:
    provider: nomad
    secrets: [NOMAD_TOKEN]
    nomad:
      job: deploy/web.nomad.hcl
      namespace: shop
```

- **Prepare:** replaces `${HERO_RELEASE}` and `${HERO_SHA}` in the job file (Nomad's own
  `${...}` stay), keeps the result, and runs `nomad job validate`.
- **Activate:** `nomad job run`, which waits for the deployment and fails if it does.
- **Rollback:** `nomad job run` with the last good release's saved job file.
- The cluster address comes from `NOMAD_ADDR` in the server's environment; put the token in
  the deploy's `secrets:`.

### `cloud_run`: Google Cloud Run

```yaml
jobs:
  image:
    steps:
      - run: |
          docker build --tag "europe-docker.pkg.dev/shop/app/web:$HERO_SHA" .
          docker push "europe-docker.pkg.dev/shop/app/web:$HERO_SHA"
deploy:
  production:
    provider: cloud_run
    cloud_run:
      service: web
      region: europe-west4
      project: shop-prod             # default: gcloud's current project
      image: "europe-docker.pkg.dev/shop/app/web:${HERO_SHA}"
```

- **Before the first deploy**, create the service yourself. heroci changes its image and its
  traffic; variables, secrets, CPU and scaling stay as you set them on the service.
- **Prepare:** creates a revision named `<service>-<release>` that gets no traffic. Cloud Run
  starts it, and the deploy fails here if it does not listen on its port.
- **Activate:** sends all traffic to that revision.
- **Rollback:** sends all traffic back to the last good release's revision. Nothing is
  rebuilt.
- heroci runs `gcloud` on the server as the `hero` user. It needs the Cloud Run Developer
  role on the service, and Service Account User on the service's own account.

### `ecs`: Amazon ECS

```yaml
deploy:
  production:
    provider: ecs
    ecs:
      cluster: prod
      service: web
      container: web                 # default: the task definition's only container
      region: eu-west-1              # default: the aws command's
      image: "123456789012.dkr.ecr.eu-west-1.amazonaws.com/web:${HERO_SHA}"
```

- **Before the first deploy**, create the service yourself, and have a job push the image.
- **Prepare:** copies the task definition the service uses now, changes that container's
  image, and registers the result as a new revision. The service does not use it yet. Tags
  on the task definition are not copied.
- **Activate:** updates the service and waits until it is stable, for up to 10 minutes. If
  ECS's own deployment circuit breaker went back to the old tasks, the deploy fails.
- **Rollback:** updates the service to the last good release's revision and waits again.
- heroci runs `aws` (version 2) on the server as the `hero` user. It needs
  `ecs:DescribeServices`, `ecs:DescribeTaskDefinition`, `ecs:RegisterTaskDefinition`,
  `ecs:UpdateService`, and `iam:PassRole` for the task's roles.

### Logging in to a cloud

- On a server inside the cloud, give the machine a role: nothing is stored.
- Elsewhere, log in once as the `hero` user, for example
  `sudo -u hero -H gcloud auth login --cred-file=key.json` or `sudo -u hero -H aws configure`.
- Or put `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` in the deploy's `secrets:`. Then a
  rollback after a crash of heroci itself cannot log in, because it runs without secrets.
- `image:` must contain `${HERO_SHA}`. With a tag that moves, such as `latest`, a rollback
  could run the broken image again.

### `plugin`: an outside provider

For a platform heroci does not know, install a program called `hero-provider-<name>` on the
server's `PATH`, in any language:

```yaml
deploy:
  production:
    provider: plugin
    secrets: [FLY_API_TOKEN]
    plugin:
      name: fly                      # runs hero-provider-fly
      with: { app: shop, regions: [ams, fra] }
```

For each step heroci runs `hero-provider-<name> <call>`, where `<call>` is `prepare`,
`activate`, `rollback` or `cleanup`, and writes one JSON request on its stdin:

```json
{
  "protocol": 1,
  "call": "prepare",
  "release": { "id": "00000042-abc1234", "sha": "abc1234...", "source": "/var/lib/hero/work/..." },
  "state": "/var/lib/hero/deploys/acme%2Fshop/production",
  "with": { "app": "shop", "regions": ["ams", "fra"] }
}
```

- **Exit status 0** means the call worked; anything else fails the step. A failure after
  `activate` makes heroci call `rollback`.
- **stderr** goes to the run's log. **stdout** is empty, or one JSON object. `prepare` may
  answer `{"dir": "..."}`: where `migrate` and command health checks run (default: the
  checkout).
- `rollback` gets the release to return to, without `source`. `cleanup` gets
  `"keep": [...]`, releases that must stay.
- `state` is a folder the plugin may keep files in, one per environment.
- The plugin gets the deploy's secrets and `HERO_RELEASE` / `HERO_SHA` as environment
  variables.
- Every call must be safe to run twice: after a crash, heroci may repeat one.
- Refuse a `protocol` you do not know. heroci raises it only for changes that would break
  plugins.

### `script`: your own commands

For anything else, give the commands:

```yaml
deploy:
  production:
    provider: script
    script:
      prepare: docker build -t myapp:$HERO_SHA .
      activate: docker compose up -d --no-deps app
      rollback: TAG=$HERO_SHA docker compose up -d --no-deps app
    health: { tcp: 127.0.0.1:8080 }
```

`prepare` and `activate` run in the checkout. `rollback` gets `HERO_RELEASE` and `HERO_SHA`
of the release to return to. `activate` and `rollback` are required.

## Zero downtime: `blue_green` and `canary`

With the `docker` or `script` provider, a `strategy:` runs the new release **next to** the
live one and moves the traffic with your reverse proxy:

```yaml
deploy:
  production:
    provider: docker
    docker: { name: web, port: 8080 }          # the port the app listens on in the container
    health: { url: "http://${HERO_UPSTREAM}/health" }
    strategy:
      type: canary                             # or blue_green
      blue: 127.0.0.1:8081
      green: 127.0.0.1:8082
      steps: [10, 50]                          # canary: percent of traffic, then 100
      step_time: 2m                            # canary: how long each step is watched
      proxy: { type: caddy, id: web }
```

Releases take turns in two **slots**, blue and green:

1. The new release starts in the idle slot (docker: container `<name>-<slot>`, published on
   the slot's address; script: `activate` runs with `HERO_SLOT` and `HERO_UPSTREAM`).
2. The health check runs **against that slot**: `${HERO_UPSTREAM}` in `url` or `tcp` is its
   address, and commands get `$HERO_UPSTREAM`. Until it passes, users see nothing.
3. **blue_green:** the proxy sends all traffic to the new slot. **canary:** the proxy sends
   each step's share, and the new slot must stay healthy for `step_time` at every step;
   then all of it.
4. The old release keeps running in the other slot. If the new one fails anywhere, including
   the verify step after the switch, the rollback is a proxy switch back: instant.

The next deploy replaces the release in the idle slot. heroci keeps which release runs where
in the environment's state folder.

### Proxies

**Caddy** (`type: caddy`): give your `reverse_proxy` handler an `@id` in Caddy's JSON config.
heroci reads it through the admin API (`admin:`, default `http://127.0.0.1:2019`) and
replaces its upstreams and load balancing; everything else in the handler stays.

```json
{ "handler": "reverse_proxy", "@id": "web", "upstreams": [{ "dial": "127.0.0.1:8081" }] }
```

**nginx, HAProxy and Traefik** read a file. On a server set up with the systemd unit, heroci
cannot write it: a whole proxy configuration can do anything root can. Instead, an
administrator installs a small helper once per upstream:

```bash
sudo hero proxy allow web --type nginx
```

```yaml
proxy: { type: nginx, name: web }
```

heroci tells the helper which address gets which share of the traffic, and nothing else. The
helper, running as root, writes the file, tests it and reloads the proxy. If the test or the
reload fails, the old file goes back and the proxy keeps what it had.

| Proxy | File (change it with `--file`) | Your part |
|---|---|---|
| nginx | `/etc/nginx/conf.d/hero-<name>.conf` | `proxy_pass http://<name>;` in your site |
| HAProxy | `/etc/haproxy/hero-<name>.cfg` | load it next to `haproxy.cfg` with a second `-f`, and `use_backend <name>` |
| Traefik | `/etc/traefik/dynamic/hero-<name>.yml` | a file provider watching the folder, and `service: <name>@file` |

The file appears with the first deploy, so add `proxy_pass` or `use_backend` after it. Builds
run as the same `hero` user, so they can move this upstream's traffic too.

To take it back, remove `hero-proxy-<type>-<name>*` from `/etc/systemd/system` and run
`systemctl daemon-reload`.

**Without the systemd unit**, heroci can write the file itself. Give `file:`, `reload:` and,
if you like, `check:` (Traefik needs only `file:`):

```yaml
proxy: { type: nginx, file: /etc/nginx/conf.d/hero-web.conf, name: web,
         check: sudo nginx -t, reload: sudo systemctl reload nginx }
```

## Health checks

Exactly one of:

| Check | Healthy when |
|---|---|
| `url: http://...` | the response status is 2xx (redirects are not followed) |
| `tcp: host:port` | a connection opens |
| `command: ...` | the command exits 0; it runs in the new release |

heroci waits up to `timeout` (default 60s) for the first healthy answer, then checks every
`interval` (default 1s) for `stable_for` (default 10s). One failure in that window rolls the
deploy back: a service that starts and then crashes does not pass.

## What protects production

- **One deploy at a time per environment.** The database refuses a second running deploy,
  even across restarts. A deploy waits for the running one to finish.
- **No going backwards.** If a newer run already deployed, an older one is skipped.
- **Freeze.** `hero freeze production --reason "launch day"` stops all deploys until
  `hero unfreeze production`.
- **Circuit breaker.** After 3 failed deploys in a row, automatic deploys (from pushes)
  pause. Deploys a person starts still run. `hero unfreeze` resumes them.
- **Crash safety.** Each step is written to a journal before it starts. If heroci dies
  mid-deploy, the next start reads it: a deploy that never reached `activate` changed
  nothing and is marked failed; one that did is rolled back.

If there is no earlier good release (the very first deploy fails), the new release stays
live and `hero envs` shows it as failed.

## Approvals

A deploy with `approval: required` waits, after the jobs pass, until a person decides:

```yaml
deploy:
  production:
    approval: required
    approval_timeout: 4h     # default 24h
    provider: release
    # ...
```

```bash
hero approvals                              # what is waiting
hero approve 42 --reason "checked staging"  # go ahead
hero reject 42 --reason "wait for Monday"   # the run fails, nothing is deployed
```

- Give `--env` when one run waits for more than one environment.
- The decision is recorded with the SSH user who made it and the reason.
  `hero status 42` shows it.
- If nobody decides before `approval_timeout`, the deploy is not done and the run fails.
- Cancelling the run cancels its approval.
- If heroci restarts while a run waits, the run is retried and waits on the **same**
  approval. A decision made in between still counts.
- **AI agents cannot approve.** `hero mcp` has no approve tool. Agents can list what waits
  (`list_approvals`) and ask you to decide.
- A waiting run keeps its worker until it is decided.

## Seeing what happened

```bash
hero deploys                      # recent deploys, with why each failed or was skipped
hero envs                         # what is live in each environment, frozen or not
hero logs <run>                   # deploy output is in the run's log, as deploy:<env>
```

Deploy states: `success`; `failed` (nothing was switched, or a rollback was impossible);
`rolled_back`; `skipped` (frozen, paused, superseded).
