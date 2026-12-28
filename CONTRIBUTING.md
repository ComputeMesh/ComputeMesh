# Contributing

Thank you for helping. Bug reports, ideas, documentation fixes and code are all welcome.

## Before you start

For a larger change, open an issue first, so we can agree on the approach. Report security problems as described in [SECURITY.md](SECURITY.md).

## Build and test

You need Go 1.26.5 or later.

```sh
go run ./cmd/demo                # the app with simulated jobs
go vet ./... && go test ./...    # tests download a temporary PostgreSQL on first run
```

| Folder | What is in it |
|---|---|
| `cmd/` | Server, agent and tools |
| `internal/` | API, scheduler, database, runtimes and web app |
| `deploy/` | Hosting your own server |
| `docs-site/` | Documentation |

## Pull requests

- Keep each one to a single change, and add a test for new behaviour.
- Never commit keys, passwords, `.env` files or company data.
- Your contribution is licensed under [Apache 2.0](LICENSE).
