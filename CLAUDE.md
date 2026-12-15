# CLAUDE.md — instructions for AI agents working on heroci

Read `PLAN.md` first. It is the source of truth for design and roadmap.
Read `STYLE.md` before writing code and `RELIABILITY.md` before touching persisted state.

## Commit small (strict)

- One commit = one small, logical change you can describe in one sentence.
- Aim for < ~300 changed lines per commit (excluding tests/generated files). Split bigger work.
- Never commit a whole milestone, package tree or feature at once.
- Every commit must pass: `go build ./... && go vet ./... && go test ./...`.
- Code + its tests in the same commit.
- Conventional Commits: `type(scope): summary` (feat, fix, refactor, test, docs, build, ci, chore).
- Work on a branch, merge to `main` through a pull request.

## Code

- Readability over cleverness: this is open source. Short functions, clear names,
  `doc.go` per package, comments explain *why*.
- Standard library first. New dependency = written reason (ADR in `docs/adr/`).
- No global state. `context.Context` first on blocking calls. Wrap errors with context.
- User-facing errors carry a stable code from `internal/errcode`.

## Commands

```bash
make check     # fmt check, vet, lint, test
make test      # go test -race ./...
make build     # builds ./bin/hero
```
