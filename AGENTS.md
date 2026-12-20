# AGENTS.md

Instructions for AI coding agents working on the heroci source code.
(Claude Code reads `CLAUDE.md`, which says the same; keep both in sync.)

1. Read `PLAN.md` (design, roadmap), `STYLE.md` (code), `RELIABILITY.md` (state and processes).
2. **Commit small:** one logical change per commit, under ~300 lines, builds and tests pass,
   Conventional Commits messages. Never commit a whole milestone at once.
3. Run `make check` before every commit.
4. Work on a branch; changes reach `main` through pull requests.
5. Standard library first; no new dependency without an ADR in `docs/adr/`.
6. User-facing errors use codes from `internal/errcode`; add a new code instead of reusing one
   with a different meaning.

## Finding your way

- `ARCHITECTURE.md` lists every package and the direction of its imports. `cmd/hero` only
  calls `internal/cli`; each command lives in its own file there.
- The user docs are `docs/*.md`, embedded in the binary. `./bin/hero docs --search <words>`
  and `./bin/hero docs --print <page>` read them; `hero mcp` serves them to you as tools.
- Generated, so never edit by hand: the CLI reference (from the commands' flags) and the
  error-code page (from `internal/errcode`).

## Keep the contracts in step

- A new or renamed key in `hero.yml` or `server.yml` must also go into
  `internal/schema/*.schema.json`; a test compares them with the Go structs.
- A new user-facing error gets a code and help text in `internal/errcode`.
- A user-facing change updates `docs/` in the same pull request.
- `--json` output and the RPC protocol are read by scripts and agents: add fields, don't
  rename or remove them.

## Checking a change

```bash
make check                          # format, vet, lint, unit tests
go test ./test/e2e/ ./test/chaos/   # real binary against a real server; kills it mid-run
GOOS=darwin go vet ./...            # heroci supports Linux and macOS
```
