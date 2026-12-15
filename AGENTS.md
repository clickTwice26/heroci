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
