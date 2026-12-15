# heroci style guide

heroci is open source and runs production deploys. Code is read far more often than it is
written, so **readability is the first requirement**. When two rules conflict, pick the version
a new contributor understands fastest.

## 1. Packages

- Everything lives under `internal/` until we deliberately commit to a public Go API.
- One package = one clear job. Its name says the job: `config`, `runner`, `deploy`.
  No `util`, `common`, `helpers` or `misc` packages.
- Every package has a `doc.go` that explains, in plain English, what it does and what it
  does **not** do.
- Dependencies point downwards (`cli` → `pipeline` → `runner`). Never import "up".

## 2. Names

- Say what it is: `jobTimeout`, not `jt`. Short names are fine for short scopes (`i`, `err`, `ctx`).
- Don't repeat the package: `config.Load`, not `config.LoadConfig`.
- Booleans read as questions: `isCached`, `allowFailure`.

## 3. Functions

- Short. If a function needs a comment explaining *what* it does, split it and name the parts.
- Comments explain **why**, not what.
- Return early; keep the happy path at the left edge.

```go
// Good
func (r *Runner) run(ctx context.Context, s Step) error {
	if s.Skip {
		return nil
	}
	return r.exec(ctx, s)
}

// Avoid
func (r *Runner) run(ctx context.Context, s Step) error {
	if !s.Skip {
		return r.exec(ctx, s)
	} else {
		return nil
	}
}
```

## 4. State and dependencies

- **No global mutable state.** Pass dependencies into constructors.
- Small interfaces, declared by the package that **uses** them.
- Prefer plain structs and functions over frameworks and reflection.

## 5. Context, time and blocking

- `ctx context.Context` is the first argument of anything that blocks, does I/O or can be cancelled.
- **Every** blocking operation has a timeout or a cancellable context. No exceptions.
- Goroutines must have a clear owner and a clear way to stop.

## 6. Errors

- Never ignore an error. If ignoring is truly correct, say why in a comment.
- Wrap with context: `fmt.Errorf("fetch %s: %w", repo, err)`.
- Lowercase messages, no trailing punctuation.
- Errors a **user** will see carry a stable code from `internal/errcode`, so they can be
  looked up in the docs and by `hero explain`.

## 7. Tests

- Table-driven tests, named after the behaviour: `TestValidate/rejects_dependency_cycle`.
- Test behaviour through the public API of the package, not private helpers.
- No sleeps to "wait for" things; use channels, contexts or polling with a deadline.
- Parsers and decoders get fuzz tests.

## 8. Dependencies

Standard library first. A new third-party module needs an ADR in `docs/adr/` that explains
why the standard library is not enough, and who maintains the module.

## 9. Formatting and tooling

`gofmt`, `go vet` and `golangci-lint` (config in `.golangci.yml`) must pass. Run `make check`.

## 10. Commits

Small, one logical change, builds and passes tests on its own. See `CONTRIBUTING.md`.
