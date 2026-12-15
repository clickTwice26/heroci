# Contributing to heroci

Thank you for helping. heroci values **readable code**, **reliability** and **small commits**.

## Setup

You need Go (see `go.mod` for the version), `git`, `make` and
[golangci-lint](https://golangci-lint.run/) v2.

```bash
git clone https://github.com/clickTwice26/heroci
cd heroci
make check    # format check, vet, lint, tests
make build    # ./bin/hero
```

## Before you write code

1. Read [STYLE.md](STYLE.md).
2. If you touch state, processes, deploys or the network, read [RELIABILITY.md](RELIABILITY.md).
3. For a new feature or dependency, open an issue first. Big decisions get an ADR in `docs/adr/`.

## Commits

- **One commit = one small, logical change** you can describe in one sentence.
- Aim for **under ~300 changed lines** (tests excluded). Split anything bigger.
- **Every commit builds and passes tests** on its own, so `git bisect` always works.
- Code and its tests go in the **same** commit.
- Use [Conventional Commits](https://www.conventionalcommits.org/):
  `type(scope): summary` — `feat`, `fix`, `refactor`, `test`, `docs`, `build`, `ci`, `chore`.
  Example: `feat(config): reject dependency cycles between jobs`.
- No unrelated changes (drive-by reformatting, renames) in the same commit.

## Pull requests

- Branch from `main`, open a pull request, keep it focused.
- Fill in the reliability questions when they apply.
- Docs are part of "done": user-facing changes update the docs in the same PR.
- CI must be green.

## Reporting security issues

Never in public issues. See [SECURITY.md](SECURITY.md).
