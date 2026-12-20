# Migrating from GitHub Actions

`hero migrate github-actions` reads your workflows and writes a `hero.yml` that does the
same work. It also prints a report of every part of every workflow:

- **converted**: means the same in heroci;
- **mapped**: works a bit differently in heroci, and the report says how;
- **needs your attention**: a person has to finish it, and the report links to the
  section of this page that explains how.

Nothing is dropped without a line in the report. What cannot run safely is turned off
(`if: false`), and a step that could not be converted becomes a step that fails with a
message, so a gap never passes as a green run.

## Convert your workflows

At the root of your repository:

```bash
hero migrate github-actions --out -     # look first: hero.yml on stdout, the report on stderr
hero migrate github-actions             # write hero.yml
hero validate && hero plan              # check it, and see what would run
hero run                                # run it on your computer
```

- `--workflow ci.yml` converts only some files (repeat it for more).
- `--dir path` reads workflows from another folder.
- `--force` replaces an existing `hero.yml`; without it, `hero migrate` never overwrites one.
- `--json` prints the file and the report as JSON, for scripts and AI agents. The MCP tool
  `convert_github_actions` does the same without writing anything.

heroci reads a single `hero.yml`, so several workflows become one file:
- `on:` holds the triggers of all of them;
- jobs with the same ID in two workflows are renamed `<workflow>-<job>`, such as
  `nightly-test`;
- each job gets an `if:` that keeps it to its own workflow's events, such as
  `event == 'schedule'` for the jobs of a nightly workflow.

Leave the GitHub workflows in place, and run heroci next to them in shadow mode (below)
until you trust it.

## Shadow mode

In shadow mode, heroci runs your pipeline on every push and pull request, next to GitHub
Actions, but **never deploys and never reports to GitHub**: its checks cannot block a pull
request or confuse anyone. Turn it on for the repository in `server.yml`:

```yaml
repos:
  acme/app:
    clone_url: https://github.com/acme/app.git
    webhook_secret_file: /etc/hero/acme-app.secret
    shadow: true
```

`hero serve` reads `server.yml` when it starts: `sudo systemctl restart hero`. Then compare the two on the same commits:

```bash
hero compare               # the last 10 commits; --limit 50 for more, --json for scripts
```

```
COMMIT   REF   HEROCI       TOOK   GITHUB ACTIONS   TOOK   SAME
3f2a9c1  main  #41 success  48s    success          3m10s  yes
9b81d0e  dev   #40 failed   52s    success          3m2s   NO
...
1 commit(s) agree, 1 differ. Look at a run with `hero logs <run>`.
```

- Each commit shows heroci's newest run of it, and every GitHub Actions job on it, which
  heroci reads as check runs through the `github` section of `server.yml`.
- A commit where the two disagree is usually a gap in the conversion: `hero logs <run>`
  shows what failed. AI agents can use the `compare_with_github_actions` MCP tool.
- When they have agreed long enough: remove `shadow: true` and restart `hero serve`, so
  heroci deploys and reports to GitHub; then delete the GitHub workflows, or turn them off
  in the repository's Actions settings. If branch protection requires GitHub Actions' checks,
  require heroci's instead.

## Triggers

| GitHub Actions | hero.yml |
|---|---|
| `push` with `branches` | `on.push.branches` |
| `pull_request` with `branches` | `on.pull_request.branches` (the branch it merges into) |
| `schedule` | `on.schedule`; both read the times as UTC |
| `workflow_dispatch` with `inputs` | `on.manual.inputs`; start with `hero run --remote --input name=value` |
| `push` with `tags` | `on.tag`; such runs have the event `tag` |
| `paths` | `paths`; GitHub's `**.js` is written `**/*.js` |
| `paths-ignore` | `paths: ["**", "!docs/**"]`: everything, then leave out what was ignored |

- `branches-ignore` and `tags-ignore` have no equivalent: heroci filters branches and tags
  only by what to include. List the ones you want instead.
- When several workflows are merged, jobs of a workflow that only runs for tags get
  `if: event == 'tag'`. Two workflows with different tag patterns are reported: heroci's
  conditions cannot match a tag against a pattern.
- `pull_request` `types` are not kept: heroci runs a pull request when it is opened and
  when it gets new commits.
- `workflow_run` on another workflow converted with it becomes `needs:`: the follower's
  first jobs need every job of the workflow it waits for, and run on that workflow's events
  (narrowed by `branches`). `github.event.workflow_run.conclusion == 'success'` becomes
  `success()`; a job with no `if:` gets `always()`, as `completed` runs whatever the result.
  To run after another repository's pipeline, use [`on.after`](pipeline.md#runs-after-another-repository).
- `pull_request_target`, `release`, `repository_dispatch` and other events
  have no trigger in heroci. Start such runs with `hero run --remote`.

## Expressions

`${{ }}` in `run:` scripts becomes a shell variable:

| GitHub | heroci |
|---|---|
| `${{ github.sha }}` | `${HERO_SHA}` |
| `${{ github.ref_name }}` | `${HERO_REF}`: the branch, or the tag in a tag run |
| `${{ github.event_name }}` | `${HERO_EVENT}` |
| `${{ github.workspace }}` | `${HERO_WORKSPACE}` |
| `${{ matrix.go-version }}` | `${HERO_MATRIX_GO_VERSION}` |
| `${{ inputs.level }}` | `${HERO_INPUT_LEVEL}` |
| `${{ needs.build.outputs.tag }}` | `${HERO_NEEDS_BUILD_TAG}` |
| `${{ secrets.NAME }}` | `${NAME}`, with `NAME` added to the job's `secrets:` |
| `${{ env.NAME }}` | `${NAME}` |

`$GITHUB_SHA`, `$GITHUB_REF_NAME`, `$GITHUB_WORKSPACE`, `$GITHUB_EVENT_NAME`, `$GITHUB_JOB`
and `$GITHUB_OUTPUT` in scripts are renamed to their `HERO_` names (`$GITHUB_REF_NAME` is
`$HERO_REF`).

heroci does not expand anything in `env:`. A value with `${{ }}` in it becomes an `export`
line at the top of each step, where the shell expands it:

```yaml
- run: |
    export VERSION="v-${HERO_SHA}"
    make release
```

`if:` is translated into heroci's [conditions](pipeline.md#conditions):
`github.ref == 'refs/heads/main'` becomes `branch == 'main'` and `'refs/tags/v1'` becomes
`tag == 'v1'`; `startsWith(github.ref, 'refs/tags/')` becomes `tag != ''`;
`github.event_name` becomes `event` (with `workflow_dispatch` as `manual`, and `push`
matching tag runs too, as a tag push is a push on GitHub); `needs.<job>.outputs.<name>`
and `success()`, `failure()` and `always()` stay. heroci's conditions are deliberately
small: they have no `contains()`, other `startsWith()`, numbers or step results. A condition that cannot be translated turns the
job or step off with `if: false`, since running it when GitHub would not (a release on
every push) is worse than not running it. Rewrite it with the names heroci has, or move the
check into the script:

```yaml
- run: |
    case "$HERO_BRANCH" in release/*) ./publish.sh ;; esac
```

`${{ steps.<id>.outputs.<name> }}` becomes `${HERO_STEPS_<ID>_<NAME>}`. Any other
`${{ }}` (such as `vars.*` or `github.token`) stays as it was. The shell rejects it, so the step fails until you replace it.

## Actions

| Action | hero.yml |
|---|---|
| `actions/checkout` | Removed: heroci checks out the commit before every job. |
| `actions/setup-go`, `setup-node`, `setup-python`, `setup-java`, `setup-dotnet`, `ruby/setup-ruby` | `container:` with the matching image and version, such as `golang:1.27` or `golang:${HERO_MATRIX_GO}`. |
| `actions/cache` | `cache:`, keyed by the files of `hashFiles(...)`. |
| `actions/upload-artifact` | `artifacts:`, with `if: always()` as `when: always`. |
| Any other action | Kept as a `uses:` step, which heroci runs. |

- A setup action becomes a container because that is how heroci pins a tool's version.
  If the server already has the tools, delete `container:` and the job runs on the server
  directly. A second setup action in the same job cannot be a second image: install that
  tool in the image, or pick an image that has both.
- Cache and artifact paths are folders and files in the repository. Paths in your home
  directory (`~/go/pkg/mod`, `~/.npm`) are dropped: on a heroci server, the home directory
  is kept between runs anyway. Patterns such as `dist/*.tar.gz` are not accepted; list the
  folder (`dist`) instead.
- Checkout settings such as `fetch-depth` or `submodules` have no equivalent; run the git
  commands you need in a step (`git submodule update --init`).
- Any other action, and local actions (`./.github/actions/...`), stay `uses:` steps:
  heroci runs composite, Node and Docker actions ([Actions](pipeline.md#actions)).
  - `with:` and `env:` keep their `${{ }}`, which heroci evaluates as GitHub does. Values
    heroci does not have (`vars.*`, `hashFiles()`, `github.event.*`) are reported.
  - The secrets they use join the job's `secrets:`. A secret the workflow or job puts in
    `env:` is given to the action in its `env:`, since actions do not get the job's secrets.
  - An input set to `${{ secrets.GITHUB_TOKEN }}` or `${{ github.token }}` is left out,
    so the action uses its default: heroci has no token made for each run.
  - An action not pinned to a commit SHA is converted with a reminder to pin it.
  - In a job with `container:` (from a setup action), actions run in that image: a Node
    action needs `node` there.
- `actions/download-artifact` and reusable workflows are replaced by a step that fails.

## Cloud logins (OIDC)

`permissions: id-token: write` (or `write-all`), on the workflow or the job, becomes
`id_token: true` on the job. heroci signs the tokens itself, with GitHub's claim names and
subjects (`repo:acme/app:ref:refs/heads/main`), and gives jobs GitHub's
`ACTIONS_ID_TOKEN_REQUEST_*` variables, so `aws-actions/configure-aws-credentials` and the
like work unchanged. Two changes outside hero.yml:
- set `oidc: { issuer: https://... }` in server.yml;
- in the cloud, trust your server's issuer in place of `token.actions.githubusercontent.com`.

See [Cloud logins without keys](oidc.md).

## Matrix, containers and services

- `strategy.matrix` becomes `matrix:`, with `include` and `exclude`, which heroci reads as
  GitHub does. Values must be plain text: objects, expressions and computed matrices
  (`fromJSON(...)`) are not supported; write the combinations you need.
- `fail-fast` and `max-parallel` are not kept: every combination runs to the end, as many
  at once as the server has workers.
- `container:` keeps its image (and its `env:`, which goes to the job). Credentials, volumes
  and other options are not supported.
- `services:` keep their image, `env:` and ports. The `--health-cmd` of `options:` becomes
  the service's `health:`; other docker options are dropped.
- Steps on the host reach a service at `$HERO_SERVICE_<NAME>_HOST:$HERO_SERVICE_<NAME>_PORT`,
  not at the host port GitHub published, such as `localhost:5432`. Update connection strings
  that hard-code the port. Containers and services need docker or podman on the server or
  agent; see [Containers and services](pipeline.md#containers-and-services).

## Outputs and files between jobs

A heroci job's outputs are what its steps write to `$HERO_OUTPUT` (`$GITHUB_OUTPUT` is
renamed), in the same format; see [Outputs](pipeline.md#outputs).

- A job output that is a `run:` step's output of the same name, `v: ${{ steps.x.outputs.v }}`,
  needs nothing more. Any other step output, an action's for example, is copied to
  `$HERO_OUTPUT` by a last step. Other values are reported.
- Jobs that need the job read it as `$HERO_NEEDS_<JOB>_<NAME>`, or
  `needs.<job>.outputs.<name>` in `if:`.
- Steps keep their `id`, and `steps.<id>.outputs.<name>` works as on GitHub: in `if:`, in an
  action's `with:`, and in scripts as `$HERO_STEPS_<ID>_<NAME>`.
- `run:` steps that write `$GITHUB_ENV`, `$GITHUB_PATH` or `$GITHUB_STEP_SUMMARY` are
  reported (actions may write them).
- Inside a job, steps share one checkout: write values to a file and read them in the next
  step.
- `actions/download-artifact` has no equivalent: a job does not receive another job's
  artifacts. Build and use the files in the same job, or combine the jobs.

## Environments and deploys

A job with `environment:` usually deploys. In heroci, deploys are `deploy:` entries, not
jobs: they lock the environment, check health and roll back on failure, and
`approval: required` replaces required reviewers. Move the deploy commands into a `deploy:`
entry with the `script` provider, or pick a provider that already does the work; see
[Deploys](deploy.md).

## Runners

heroci runs a job on the server, or on an agent whose labels match its `runs_on`:

| `runs-on` | `runs_on` |
|---|---|
| `ubuntu-latest`, `ubuntu-24.04`, ... | `[linux]` |
| `macos-latest`, ... | `[darwin]` |
| `windows-latest`, ... | `[windows]`, which no machine has: heroci runs on Linux and macOS only, so port the job or leave it on GitHub |
| `[self-hosted, linux, gpu]` | `[linux, gpu]` |

The job runs with the tools installed on that machine, not on a GitHub image. Install what
the job needs, or give it a `container:`. `runs-on: ${{ matrix.os }}` cannot pick a machine
per combination: give each OS its own job. See [Build agents](build-agents.md).

## Shells

heroci runs each `run:` with `sh -e`; GitHub uses bash. On Debian and Ubuntu, `sh` is dash,
which lacks bash features such as `[[ ]]`, arrays and `set -o pipefail`. So:

- a step with `shell: bash` is wrapped in `bash -eo pipefail -c '...'`;
- a step that uses bash-only syntax is wrapped in `bash -e -c '...'`;
- other scripts stay as they are.

The wrapped steps need bash on the machine or in the container. Other shells (`pwsh`,
`python`) are not converted: call them from the script, such as `python3 script.py`.

## Secrets

Every secret a job uses is listed in its `secrets:`, and steps get it as an environment
variable of the same name. Add each one to the server before the first run:

```bash
hero secrets set NPM_TOKEN
```

- `env: { NPM_TOKEN: ${{ secrets.NPM_TOKEN }} }` becomes `secrets: [NPM_TOKEN]`.
- A secret used under another name (`TOKEN: ${{ secrets.NPM_TOKEN }}`) becomes
  `export TOKEN="${NPM_TOKEN}"` at the top of the steps.
- `secrets.GITHUB_TOKEN` and `github.token` have no equivalent. For the GitHub CLI, store a
  token of your own as a secret.

See [Secrets](secrets.md).

## Other settings

- `permissions:` is not needed: heroci talks to GitHub with its GitHub App.
- `concurrency:` of a workflow becomes hero.yml's `concurrency:`, with `github.ref` as
  `${branch}`. hero.yml has one group for the whole run, so job-level groups and the groups
  of other workflows are not converted.
- Job `name:` and `run-name:` are not kept: heroci shows jobs by their ID.
- Keys the converter does not know are listed in the report, never dropped quietly.

## Example

This workflow:

```yaml
on:
  push: { branches: [main] }
  pull_request:
jobs:
  test:
    runs-on: ubuntu-latest
    strategy:
      matrix: { go: ["1.26", "1.27"] }
    services:
      db:
        image: postgres:17
        env: { POSTGRES_PASSWORD: test }
        options: --health-cmd pg_isready
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: "${{ matrix.go }}" }
      - run: go test ./...
        env:
          DATABASE_URL: postgres://postgres:test@localhost:5432/postgres
```

becomes:

```yaml
version: 1
on:
  push:
    branches:
      - main
  pull_request: {}
jobs:
  test:
    runs_on:
      - linux
    matrix:
      go:
        - "1.26"
        - "1.27"
    container: golang:${HERO_MATRIX_GO}
    services:
      db:
        image: postgres:17
        env:
          POSTGRES_PASSWORD: test
        health: pg_isready
    steps:
      - run: go test ./...
        env:
          DATABASE_URL: postgres://postgres:test@localhost:5432/postgres
```

The report then points at the one thing left to do: steps in the container reach the
database by its name, so `DATABASE_URL` should use the host `db` instead of `localhost`.
