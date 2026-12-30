# Guide for AI coding assistants

The short version of [CONTRIBUTING.md](CONTRIBUTING.md), which also says where everything is.

## Commands

```sh
go run ./cmd/demo                       # the app with simulated jobs
gofmt -l . && go vet ./...              # formatting and common mistakes
go test ./internal/... ./cmd/...        # fast
go test ./test                          # the whole system, with its own PostgreSQL
```

## Rules

- Prefer the simplest solution, and the standard library. The web app has no build step and no framework.
- The server decides who may do what. Hiding a button is not enough.
- Every route of the API needs a sign-in, or a reason why not. `TestAttacks` tries all of them.
- Put text from users on the page as text, never as HTML.
- `migrations/001_init.sql` runs at every start: each statement must be safe to repeat, and keep existing data.
- Treat money as whole numbers, in millionths of a euro.
- Add a test for new behaviour, and update `docs-site/` in the same change. Say plainly what is not tested.
- Never commit keys, passwords, or names and data of real companies. Examples use invented ones.
