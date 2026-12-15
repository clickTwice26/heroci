# Architecture

This file describes the code **as it exists today**. For the full design and future work, see
[PLAN.md](PLAN.md). Keep this file updated in the same pull request that changes the structure.

## One binary

`cmd/hero` is the only entry point. It hands its arguments to `internal/cli`, which picks a
command. Today the commands run the pipeline engine locally; later the same binary will also be
the server daemon (`hero serve`), agent and MCP server.

## Packages (current)

```
cmd/hero            entry point: builds the CLI and exits with its code
internal/cli        commands (validate, plan, run, explain, version) and the subcommand router
internal/config     reads hero.yml, reports problems with line numbers
internal/expr       tiny, safe expression language used by `if:`
internal/pipeline   turns a config into a plan: matrix expansion, job selection, ordering
internal/runner     runs a plan: shell steps in process groups, timeouts, parallel jobs, logs
internal/workspace  facts about the local git checkout (sha, branch)
internal/errcode    stable error codes (HERO-Exxxx) shown to users and documented
```

Dependencies only point downwards:

```
cli ──▶ pipeline ──▶ config ──▶ expr
 │         │
 │         └────────▶ expr
 └──▶ runner ──▶ pipeline
 └──▶ workspace
(errcode is used by all)
```

## Flow of `hero run`

1. `config.Load` reads and validates `hero.yml`.
2. `pipeline.Build` expands matrices, selects jobs and their dependencies, and orders them.
3. `runner.Run` starts every job whose dependencies are done, in parallel up to a limit,
   evaluates `if:` conditions, runs steps through the shell and streams prefixed logs.
4. The CLI prints a summary and exits non-zero if any required job failed.
