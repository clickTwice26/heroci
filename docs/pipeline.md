# The pipeline file: hero.yml

`hero.yml`, at the root of your repository, says what to build and test, and where to deploy.
`hero validate` checks it and points at the line of every problem. `hero plan` shows what
would run, without running it. `hero schema` prints the JSON Schema, so your editor can
autocomplete the file.

```yaml
version: 1

on:
  push: { branches: [main] }
  pull_request: { branches: [main] }

env: { GOFLAGS: -mod=readonly }

jobs:
  test:
    matrix: { go: ["1.26", "1.27"] }
    steps:
      - run: go vet ./...
      - run: go test -race ./...
        inputs: ["**/*.go", go.mod, go.sum]

  build:
    needs: [test]
    steps:
      - run: go build -o dist/app ./cmd/app
```

## Jobs and steps

- A **job** is a list of steps that run in order, in one checkout of your repository.
- Jobs run **in parallel**, unless `needs:` makes one wait for others.
- Every step is a shell command (`sh -e`). A step that fails stops its job, and the jobs
  that need it are skipped.

| Key | On | Meaning |
|---|---|---|
| `needs` | job | Jobs that must succeed first. |
| `if` | job, step | A condition; see Conditions below. |
| `env` | file, job, step | Environment variables. Later ones win: file, then job, then step. |
| `matrix` | job | Runs the job once per combination, e.g. `{ go: ["1.26", "1.27"] }`. Each value is in `$HERO_MATRIX_GO`. See Matrix below. |
| `timeout` | job, step | Default 60m for a job, 15m for a step. Nothing runs without a time limit. |
| `allow_failure` | job, step | A failure is shown, but does not fail the run. |
| `working_dir` | job, step | Directory to run in, relative to the repository. |
| `secrets` | job | Secrets the steps get as environment variables; see the secrets page. |
| `artifacts` | job | Files kept on the server after the job, to download; see Artifacts below. |
| `cache` | file, job | Directories kept between runs on the server; see Cache below. |
| `inputs` | step | Files the step depends on; see Skipping unchanged steps below. |
| `runs_on` | job | Labels the machine must have, e.g. `[linux, gpu]`; see the build agents page. |
| `container`, `services` | job | Run in an image, with containers beside it; see Containers and services below. |

Every step also gets `CI=true` and `HERO_*` variables:
- `HERO_EVENT`
- `HERO_SHA` and `HERO_SHORT_SHA`
- `HERO_BRANCH`, empty in a tag run
- `HERO_TAG`, in a tag run only
- `HERO_REF`: the branch, or in a tag run the tag
- `HERO_JOB` and `HERO_JOB_ID`
- `HERO_WORKSPACE`
- `HERO_MATRIX_<KEY>` for each matrix value
- `HERO_OUTPUT` and `HERO_NEEDS_<JOB>_<NAME>`; see Outputs below

## Triggers

```yaml
on:
  push: { branches: [main, "release/*"], paths: ["src/**", "go.mod", "!**/*.md"] }
  pull_request: { branches: [main] }
  tag: ["v*"]
  schedule: ["0 3 * * *"]
  manual: {}
  after: [{ repo: acme/lib, branches: [main] }]
```

- `push` runs for pushes to the listed branches, or to any branch with no list.
- `pull_request` runs for pull requests into the listed branches, when they are opened and
  when they get new commits. Pull requests from forks never run: see the GitHub page.
- `tag` runs when a tag matching one of the patterns is pushed. The run's event is `tag`,
  `$HERO_TAG` is the tag's name and `$HERO_BRANCH` is empty.
- Branch and tag patterns are shell globs: `release/*` matches `release/1.2`, not
  `release/1/2`.
- `paths` runs only when a changed file matches. A push compares with the commit before it;
  a pull request with the branch it merges into, from where they parted.
  - Patterns are read in order; one starting with `!` leaves files out again. `["**",
    "!docs/**"]` is everything except docs.
  - `*` stays within a directory; `**` is any number of them.
  - When the changes cannot be listed (the first push of a new branch), the run goes ahead,
    and its log says why.
- `schedule` and `manual` are below; `after` is under Runs after another repository.

## Inputs for manual runs

Runs you start by hand (`hero run`, `hero run --remote`, or an agent's `trigger_run`) can
take inputs:

```yaml
on:
  manual:
    inputs:
      level: { default: quick, options: [quick, full], description: How much to test }
      target: { required: true }
```

```bash
hero run --remote --input target=eu --input level=full
```

- Steps get each input as `$HERO_INPUT_<NAME>`, e.g. `$HERO_INPUT_LEVEL`.
- `if:` gets it as `inputs.<name>`, e.g. `if: inputs.level == 'full'`.
- A value not in `options`, an unknown name, or a missing `required` input stops the run
  before anything starts (error `HERO-E1301`).
- Runs started by a push or a pull request get the defaults.
- `hero rerun` keeps the inputs of the run it repeats.

## Schedules

`on.schedule` runs the pipeline at set times, on the repository's **default branch**:

```yaml
on:
  schedule: ["0 3 * * *", "@weekly"]   # 03:00 UTC every day, and Sunday midnight
```

- Each schedule has five fields: minute, hour, day of the month, month and day of the week
  (0 or 7 is Sunday).
- Each field takes `*`, a number, a range (`1-5`), a list (`1,15`) and steps (`*/15`).
- `@hourly`, `@daily`, `@weekly`, `@monthly` and `@yearly` work too.
- Times are **UTC**, so daylight saving time never moves a run.
- Runs have the event `schedule`, so `if: event == 'schedule'` picks out nightly-only steps.
- The server reads `on.schedule` from the default branch. A change to it counts once the
  server has fetched that branch, which happens on every push it builds.
- If the server was down when a schedule should have fired, the missed time runs **once** at
  the next start, looking back a week at most.
- A newly added repository starts counting from the moment the server first sees it.
- `hero run` on your computer ignores schedules.

## Runs after another repository

`on.after` runs the pipeline on the repository's **default branch** when a run of another
repository on the same server ends, like GitHub's `workflow_run` across repositories. For
example, test an app again whenever its library's main branch passes:

```yaml
on:
  after:
    - repo: acme/lib          # in the server's server.yml
      branches: [main]        # its runs on these branches; none means any
      status: [success]       # the default; add failed to run after failures too
```

- The server reads `on.after` from the default branch, and looks for ended runs every
  10 seconds. Runs that ended while the server was down are still seen at the next start.
- Runs have the event `after`. `hero status <run>` shows the run that started one.
- Several runs ending at once start one run, which builds the default branch as it is then.
- Chains stop at three levels (a push's run, a run after it, and a run after that), so two
  repositories that follow each other cannot run forever.
- A repository newly added to `on.after` follows runs that end from then on.

## Conditions

`if:` takes a small expression. It runs no code. You can use:
- `==`, `!=`, `&&`, `||`, `!` and parentheses;
- `'strings'`, `true` and `false`.

The names it knows:
- `event` (`push`, `pull_request`, `tag`, `manual`, `schedule` or `after`), `branch`, `tag` and `sha`;
- in jobs and steps, also `job`, `matrix.<key>` and `inputs.<name>`;
- `needs.<job>.outputs.<name>`, for the jobs listed in `needs`; see Outputs below.

The functions:
- `success()`: everything before succeeded. This is the default.
- `failure()`: something before failed.
- `always()`: run in every case.

```yaml
- run: ./notify-failure.sh
  if: failure() && branch == 'main'
```

## Matrix

```yaml
jobs:
  test:
    matrix:
      go: ["1.26", "1.27"]
      os: [linux, mac]
      exclude: [{ go: "1.26", os: mac }]
      include:
        - { go: "1.27", race: "yes" }   # adds race=yes to both go=1.27 jobs
        - { go: "1.28", os: linux }     # fits none: a job of its own
```

- The job runs once per combination of the values: here `go=1.26,os=linux`,
  `go=1.27,os=linux` and `go=1.27,os=mac` (with `race=yes`), and `go=1.28,os=linux`.
- `exclude` drops every combination that has all of an entry's values. It may only name
  the matrix's own keys.
- `include` adds an entry's keys to every combination it does not contradict. It may add
  keys, and change keys an earlier entry added, but not the matrix's own values. An entry
  that fits no combination becomes a job of its own.
- This is how GitHub Actions reads `include` and `exclude`, so a converted workflow runs the
  same jobs.
- A matrix that `exclude` empties is an error.

## Skipping unchanged steps

A step with `inputs:` is skipped when nothing it depends on has changed since its last
success. Nothing it depends on means:
- every file matching the patterns;
- the command;
- the job's and the step's `env`;
- the working directory.

The log then says `inputs unchanged, skipped`, and the step counts as a success.

```yaml
- run: go test ./...
  inputs: ["**/*.go", go.mod, go.sum, "testdata/**"]
```

- Patterns are relative to the repository. `*` matches within one folder, and `**` matches
  any number of folders.
- A step that fails is never skipped the next time.
- Fingerprints are kept per checkout on your computer (`hero run --no-skip` ignores them),
  and per repository on the server.
- Pull request runs can skip steps but never record a success, so a pull request cannot make
  other branches skip a step.
- When heroci cannot read the inputs, the step runs. A doubt is never a reason to skip.
- **List everything the result depends on.** A file you leave out can change without the step
  running again. Tool versions also count: `go.mod` pins Go's version, but a system
  compiler upgrade is not seen. When in doubt, leave `inputs:` out.
- Secret values are not part of the fingerprint, so heroci never writes them to disk in
  any form. If a step's result depends on a secret's value, don't give it `inputs:`.

## Cache

Each server run starts from a fresh checkout. `cache:` keeps directories such as
`node_modules` from one run to the next:

```yaml
jobs:
  build:
    cache:
      - key: [package-lock.json]
        paths: [node_modules]
    steps:
      - run: test -d node_modules || npm ci
      - run: npm run build
```

- Before the steps, a cache whose `key` files are unchanged is unpacked into the checkout.
  The log says `cache restored`.
- After the job **succeeds**, a cache that was not found is saved. A failed job saves
  nothing, so a broken build never ends up in the cache.
- The key also covers the `paths`, the matrix values and the server's platform.
- `cache:` at the top of the file applies to every job. A job's own `cache:` adds to it.
- `paths` are relative to the repository. Your home directory (`~/go/pkg/mod`,
  `~/.cargo`) already persists between runs on the server, so it needs no cache.
- Pull request runs use caches but never save one, so a pull request cannot plant files
  that other branches' runs restore.
- Caches unused for 7 days are deleted. Each repository has its own.
- `hero run` on your computer ignores `cache:`: there, the checkout is your own working copy.
- A cache can never write outside the checkout, not even through a symbolic link committed
  to the repository.

## Artifacts

`artifacts:` keeps files a job made, such as a binary or test reports, on the server:

```yaml
jobs:
  build:
    steps:
      - run: go build -o dist/app ./cmd/app
    artifacts: { paths: [dist/app], retention: 720h }
  test:
    steps:
      - run: go test -json ./... > report.json
    artifacts: { paths: [report.json], when: always }
```

```bash
hero artifacts 42                        # list what run 42 kept
hero artifacts 42 --job build            # unpack into ./artifacts-42
hero artifacts 42 --job build --tar a.tar.gz
```

- `when` is `success` (the default), `failure` or `always`.
- `retention` defaults to 720h (30 days). Expired artifacts are deleted within the hour.
- A path that does not exist is listed as missing in the log. If none exists, nothing is
  kept, and the job's result does not change.
- A matrix job keeps one set per combination, named by its job ID, e.g. `test[go=1.27]`.
- Agents can list them with the MCP tool `list_artifacts`.
- `hero run` on your computer ignores `artifacts:`: the files are already in your checkout.

## Outputs

A job can hand short values, such as a version or an image tag, to the jobs that need it.
Its steps write `name=value` lines to the file `$HERO_OUTPUT`:

```yaml
jobs:
  build:
    steps:
      - run: echo "tag=$(git describe --tags)" >> "$HERO_OUTPUT"
  deploy:
    needs: [build]
    if: needs.build.outputs.tag != ''
    steps:
      - run: ./deploy.sh "$HERO_NEEDS_BUILD_TAG"
```

- Jobs that list the job in `needs` get each output as `$HERO_NEEDS_<JOB>_<NAME>` (`-`
  becomes `_`), and in `if:` as `needs.<job>.outputs.<name>`. Other jobs do not.
- A value over several lines is written as on GitHub: a line `name<<EOF`, the lines, then
  a line `EOF`.
- An output a needed job did not write reads as `''` in `if:`, and is unset in steps.
- When matrix jobs write the same output, the job later in the plan wins.
- Outputs are for short values, 1 MiB in all per job. Pass files with artifacts.
- A line the job cannot read fails the job.

## Concurrency groups

On the server, `concurrency:` keeps runs from overlapping, for example two deploys of the
same branch:

```yaml
concurrency: { group: "deploy-${branch}" }
```

Only one run of a group runs at a time, and its deploys are part of it:
- A newer run waits for the running one to finish.
- When several are waiting, only the **newest** goes ahead. The others are cancelled, so a
  burst of pushes ends with the last commit built, not each one in turn.
- With `cancel_in_progress: true`, a newer run cancels the running one instead of waiting.
- The group name can use `${branch}` (a tag run's tag), `${event}` and `${repo}`. Groups never span
  repositories.
- A run that waits keeps its worker. Give the server enough `workers:` in `server.yml` for
  the groups you expect to wait at the same time.
- `hero run` on your computer ignores `concurrency:`.

## Containers and services

A job can run its steps inside an image, and start containers it needs, such as a database
for the tests. heroci uses the `docker` or `podman` command on the machine that runs the job
(set `HERO_CONTAINER_ENGINE` to pick one).

```yaml
jobs:
  test:
    matrix: { go: ["1.26", "1.27"] }
    container: golang:${HERO_MATRIX_GO}   # optional: steps run in this image
    services:
      db:
        image: postgres:17
        env: { POSTGRES_PASSWORD: test }
        ports: [5432]
        health: pg_isready -U postgres     # run inside the service until it exits 0
    steps:
      - run: go test ./...                 # DATABASE_URL built from the variables below
        env: { DATABASE_URL: "postgres://postgres:test@$HERO_SERVICE_DB_HOST:$HERO_SERVICE_DB_PORT/postgres" }
```

- Each service gets `HERO_SERVICE_<NAME>_HOST` and `HERO_SERVICE_<NAME>_PORT` (and
  `_PORT_<n>` for each port).
  - With `container:`, steps reach a service by its name on its own port.
  - Without it, steps run on the host and reach the service on `127.0.0.1`, on a port the
    engine picked. Only the listed `ports` are published there.
- The checkout is mounted at the same path, and steps run as heroci's own user, so the
  files they write stay heroci's.
- Only the variables heroci and hero.yml set (and the job's secrets) go into the
  container. The host's `PATH` and `HOME` do not.
- Everything is removed when the job ends, including when it fails or is cancelled. If
  heroci stops without cleaning up, the server removes what is left the next time it
  starts. Everything heroci creates has the label `dev.heroci.owner`.
- An image name can use the job's variables, so a matrix can choose the image.
- Service health checks wait up to 2 minutes.

## Deploys

`deploy:` lists environments to deploy to after the jobs succeed, with health checks, rollback and optional approval (`approval: required`). The deploy page explains them.
