# ComputeMesh

**Run workloads close to where you need them, on computers from companies you trust.**

ComputeMesh is a marketplace where companies share idle machines and run isolated jobs on each other's hardware. Customers choose a machine by latency, location and price. Providers earn from capacity that would otherwise sit unused.

> [!WARNING]
> ComputeMesh is an early preview. It has had no outside security review, and online payments are not built. A machine's owner can read the data of jobs that run on it, so do not send sensitive data to another company's machine.

## Why we built it

- **Idle hardware is wasted.** Many companies own computers that do nothing for much of the day, while others need more power for a few hours.
- **Distance costs time.** A large cloud has a limited number of regions. A partner's machine can be in your city or country.
- **Trust matters.** You should know who runs your work, and where.

Proximity helps only if a partner machine really is closer than your alternative. ComputeMesh has not been benchmarked against public clouds.

![A job with location and latency rules is matched to nearby machines. The figures are examples.](docs-site/public/arch-placement.svg)

## Features

**Run work**
- Ready-made jobs (embeddings, text from PDFs and images, data cleaning, video and more) or your own container
- Jupyter notebooks in the browser
- Model endpoints, with streamed answers
- Rented Kubernetes clusters, used with `kubectl` from your computer
- Agent tasks, including always-on agents, on your own machines
- CI/CD builds for GitHub Actions and GitLab CI, on your own machines (not yet tried against a real repository)
- Access for AI assistants through MCP

**Choose where it runs**
- Latency measured from your browser, your storage or a place you name, with a limit you set
- Country or EU-only placement
- A record of the machine, location and latency of each run

**Share hardware**
- Mac and Linux machines, Kubernetes clusters and Docker hosts; Windows through WSL2 (early, and slow to start jobs)
- You set the price and accept each partner
- The agent only connects outwards, so no inbound port is needed

**For companies**
- Single sign-on, company teams and roles
- Partnerships, prepaid credit and per-second billing
- Activity log, email and chat notifications

## Architecture

![Customers reach the ComputeMesh control plane through the web console, command line or API. An agent at the provider site connects out to it and runs each job in its own virtual machine or sandbox.](docs-site/public/arch-overview.svg)

| Component | What it does |
|---|---|
| Server (Go) | Web app, API, scheduler and billing |
| PostgreSQL | Accounts, jobs, leases and billing records |
| Keycloak | Sign-in with OpenID Connect |
| Agent (Go) | Runs on each machine and executes jobs |

### What happens to a job

![The eight steps of a job between the customer, the server and the machine.](docs-site/public/arch-job.svg)

### Isolation

| Machine | How jobs are isolated | Partners' jobs |
|---|---|---|
| Mac, or Linux with KVM | A virtual machine for each job | Yes |
| Linux with Docker and gVisor | gVisor sandbox | Only if the customer accepts this level |
| Kubernetes with gVisor and enforced network policy | gVisor sandbox and network rules | Only if the customer accepts this level |
| Linux with KVM and Firecracker | A microVM for each job, batch jobs only | Yes |
| Plain Docker or Kubernetes | Shared kernel | No, the owner's jobs only |

Ordinary jobs and notebooks have no network. Confidential computing is not built.

![Network access for each kind of workload.](docs-site/public/arch-network.svg)

## Tested on

Each of these connected to a hosted server, ran a job, and kept it away from the internet, the cloud provider's credentials and the host's files.

| Machine | Isolation | Notes |
|---|---|---|
| Linux cloud server, x86 and ARM | gVisor | Needs Docker first |
| Linux container host | gVisor | Added as an ordinary Linux machine |
| Linux with hardware virtualisation (KVM) | A VM for each job | |
| Managed Kubernetes cluster | gVisor | gVisor and network policy set up first |
| Windows Server 2025 with WSL2 | A VM for each job | A one-line job took about 4 minutes |

Not tested: graphics processors and Windows 11. Serverless container services are not supported, because they give no access to the host. Macs are used for development.

## Try it

The demo needs only Go. Jobs are simulated and nothing is kept:

```sh
go run ./cmd/demo
```

To run real jobs on a Mac, you need Go, Docker and [Lima](https://lima-vm.io):

```sh
docker run -d --name mesh-db -p 127.0.0.1:5432:5432 -e POSTGRES_PASSWORD=dev -e POSTGRES_DB=mesh postgres:17-alpine
export DATABASE_URL="postgres://postgres:dev@127.0.0.1:5432/mesh?sslmode=disable"
export MESH_API_KEY=$(openssl rand -hex 16)
echo "$MESH_API_KEY"     # you sign in with this
go run ./cmd/api         # then open http://127.0.0.1:8080
```

Choose **Add your hardware** and run the command it shows. Build the agent downloads first with `tools/build-agents.sh`.

A preview runs at [computemesh.io](https://computemesh.io). To host your own, see [`deploy/hosted`](deploy/hosted) and [Running ComputeMesh](docs-site/guide/operations.md). The preview runs on that setup. It has no automatic backups or monitoring yet.

## Documentation

- [Why ComputeMesh](docs-site/guide/why.md)
- [How it works](docs-site/guide/how-it-works.md)
- [Run a job](docs-site/guide/run-jobs.md)
- [Share your hardware](docs-site/guide/providers.md)
- [Security](docs-site/guide/security.md)
- [Product status](docs-site/guide/status.md): what is tested, known problems and what is not built

## Development

```sh
go vet ./... && go test ./...
```

The tests download a temporary PostgreSQL on first run and use a stand-in for the job runtime.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
