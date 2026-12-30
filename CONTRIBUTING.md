# Contributing

Thank you for helping. Bug reports, ideas, documentation and code are all welcome, and so are first contributions.

By taking part you agree to the [code of conduct](CODE_OF_CONDUCT.md).

## Where to start

- **You miss something, or it could be better:** [request a feature or an improvement](https://github.com/ComputeMesh/ComputeMesh/issues/new?template=idea.yml).
- **Something is broken:** [open an issue](https://github.com/ComputeMesh/ComputeMesh/issues/new/choose).
- **You want to write code:** look for issues labelled `good first issue`, and say there that you are working on it.
- **A larger change:** open an issue first, so that we agree on the approach before you spend time on it.
- **A security problem:** do not open an issue. Follow [SECURITY.md](SECURITY.md).

## Set up

You need [Go](https://go.dev/dl/) 1.26.5 or later.

```sh
git clone https://github.com/ComputeMesh/ComputeMesh.git
cd ComputeMesh
go run ./cmd/demo        # the app with simulated jobs; open the link it prints
```

To run real jobs, follow [Try it on your computer](docs-site/guide/try-it.md).

## Test

```sh
go vet ./...
go test ./internal/... ./cmd/...            # fast
go test ./test                              # the whole system, a few minutes
go test ./test -run TestMarketplace -v      # one test
go test ./test -run TestAttacks             # attacks on a local copy
```

The tests in `test/` download and start a temporary PostgreSQL. You do not need to install one. Pull requests run all tests with the race detector, a formatting check, a vulnerability check, code analysis and a search for committed passwords.

`TestAttacks` plays strangers, other companies, members without rights and machines, and tries every route of the API. A new route is included by itself. When you fix a security problem, add the attack there.

To test real GPU jobs, Kubernetes and GitLab, make a temporary Linux machine with an NVIDIA card and follow the notes at the top of `test/gpu/setup.sh`, `run.py`, `kind.sh` and `gitlab.sh`. Delete the machine afterwards.

To see the documentation while you edit it, you need Node.js:

```sh
cd docs-site && npm ci && npm run dev
```

## Where things are

| Folder | What is in it |
|---|---|
| `cmd/api`, `cmd/agent` | The server, and the program that runs on each machine |
| `cmd/mesh`, `cmd/mcp` | The command line tool, and access for AI assistants |
| `cmd/demo` | The app with simulated jobs |
| `internal/api` | HTTP API, sign-in, emails |
| `internal/scheduler`, `internal/store` | Which job runs where, and the database |
| `internal/agent`, `internal/runtime` | Running jobs in virtual machines and containers |
| `internal/web/static` | The web app: plain HTML, CSS and JavaScript, no build step |
| `internal/confidential`, `guest/` | Confidential jobs, in development |
| `migrations/` | The database schema. It runs at every start, so each statement must be safe to repeat |
| `test/` | Tests of the whole system |
| `deploy/`, `tools/` | Hosting, job images and build scripts |
| `docs-site/` | Documentation |

[Architecture](docs-site/guide/architecture.md) explains how the parts work together.

## Write code

- Format it with `gofmt`, and prefer the simplest solution that works.
- Prefer the standard library. Explain in the pull request why a new dependency is needed.
- Add a test for new behaviour, and for the bug you fix.
- Check permissions on the server. Hiding a button is not enough.
- Show what users typed as text, never as HTML.
- Update the documentation in the same pull request. Say plainly what is not tested.
- Never commit keys, passwords, `.env` files, or names and data of real companies.

AI coding assistants can read the short version of these rules in [AGENTS.md](AGENTS.md). You are responsible for what you submit, however it was written.

## Open a pull request

1. Fork the repository and create a branch.
2. Keep to a single change, and describe what it does and how you tested it.
3. Make sure the checks pass. A maintainer reviews it, may ask for changes, and merges it.

The maintainers decide what is merged. If a change is declined, we say why.

Your contribution is licensed under [Apache 2.0](LICENSE).
