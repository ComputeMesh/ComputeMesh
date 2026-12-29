<p align="center"><img src="docs-site/public/logo.svg" width="72" alt=""></p>

<h1 align="center">ComputeMesh</h1>

<p align="center"><strong>Share idle GPUs and computers with companies you trust, and run AI jobs close to where you need them.</strong></p>

<p align="center">
  <a href="#try-it-in-one-minute">Try it</a> ·
  <a href="docs-site/guide/getting-started.md">Get started</a> ·
  <a href="https://docs.computemesh.io">Documentation</a> ·
  <a href="docs-site/guide/security.md">Security</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

<p align="center">Apache 2.0 · Self-hosted or hosted preview · Early preview</p>

ComputeMesh is an open-source marketplace for GPU and other computing power between companies. A provider adds a machine with one command. A customer picks a task and a machine by latency, location and price. ComputeMesh can run in a signal-only mode, where job data goes between the customer's storage and the provider's machine; names, sizes, prices and storage keys, and the logs of jobs where you choose to keep them, still pass through ComputeMesh. Both companies must agree before anything runs, and the provider's terms are enforced.

<p align="center"><a href="https://youtu.be/jFyblS-k2bs"><img src="docs-site/public/video.jpg" width="720" alt="Watch the video: What is ComputeMesh? (80 seconds, on YouTube)"></a></p>
<p align="center"><sub>Watch on YouTube · 80 seconds</sub></p>

![The ComputeMesh overview: free capacity, running jobs, earnings and daily charts.](internal/web/static/screens/overview.png)
<p align="center"><sub>Example data</sub></p>

![A job with location and latency rules is matched to nearby machines. The figures are examples.](docs-site/public/arch-placement.svg)

| If you need computing power | If you have idle machines |
|---|---|
| Run AI and other jobs without buying servers | Earn from capacity that would sit unused |
| Choose machines near your users or data | Set your price and accept each partner |
| Keep work in a country or in the EU | Open no inbound ports: the agent connects outwards (optional SSH needs one) |
| Pay per second of use | Remove a machine at any time |

## Try it in one minute

You need only [Go](https://go.dev/dl/) 1.26.5 or later. The demo simulates jobs and keeps nothing.

```sh
git clone https://github.com/ComputeMesh/ComputeMesh.git
cd ComputeMesh
go run ./cmd/demo        # open the link it prints
```

To run real jobs, follow [Get started](docs-site/guide/getting-started.md). To use the hosted preview at [computemesh.io](https://computemesh.io), which is by invitation, [open an issue](https://github.com/ComputeMesh/ComputeMesh/issues) asking for access. Issues are public, so leave out private details.

> [!WARNING]
> ComputeMesh is an early preview. It has had no outside security review, and online payments are not built. A machine's owner can read the data of jobs that run on it, so do not send sensitive data to another company's machine.

## AI workloads and AI agents

- **AI jobs:** ready-made embeddings, answering prompts and speech to text, or your own container. Prompts and speech to text were tested on an NVIDIA Tesla T4.
- **AI agents:** run your agent once or keep it always on. Agents that need the internet run only on your own machines, not a partner's.
- **AI assistants:** tools that support MCP, such as Claude, can list machines, run jobs and read results. In signal-only mode they run jobs on files in your storage and cannot read the results.
- **Model endpoints:** serve a model with streamed answers, when you host ComputeMesh yourself with signal-only mode off.

More in [AI workloads and agents](docs-site/guide/ai.md).

## Features

**Run work**
- Ready-made jobs (embeddings, text from PDFs and images, data cleaning, video and more) or your own container
- Pods you open with your own `ssh`, straight to the machine
- Web apps in pods, opened from the browser over HTTPS, straight on the machine
- Self-hosted servers only: Jupyter notebooks, model endpoints with streamed answers, and rented Kubernetes clusters
- AI agents, once or always on, on your own machines
- CI/CD builds for GitHub Actions and GitLab CI, on your own machines (not yet tried against a real repository)
- Access for AI assistants through MCP

**Choose where it runs**
- Agreements: a provider sets hours, days, job length, price, countries and isolation; customers accept them, and ComputeMesh enforces them
- Latency measured from your browser, your storage or a place you name, with a limit you set
- Country or EU-only placement
- A record of the machine, location and latency of each run

**Share hardware**
- Mac and Linux machines, Kubernetes clusters and Docker hosts; Windows through WSL2 (early, and slow to start jobs)
- You set the price and accept each partner
- The agent only connects outwards, so no inbound port is needed unless you offer SSH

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

![The nine steps of a job between the customer, their storage, ComputeMesh and the provider machine.](docs-site/public/arch-job.svg)

The diagrams show [signal-only mode](docs-site/guide/hosting.md#signal-only), as on computemesh.io: job data goes between your storage and the machine, and logs are stored only for jobs where you choose to keep them. Names, sizes, prices and storage keys still pass through ComputeMesh. A self-hosted server can also carry files itself.

### Isolation

| Machine | How jobs are isolated | Partners' jobs |
|---|---|---|
| Mac, or Linux with KVM | A virtual machine for each job | Yes |
| Linux with Docker and gVisor | gVisor sandbox | Only if the customer accepts this level |
| Kubernetes with gVisor and enforced network policy | gVisor sandbox and network rules | Only if the customer accepts this level |
| Linux with KVM and Firecracker | A microVM for each job, batch jobs only | Yes |
| Plain Docker or Kubernetes | Shared kernel | No, the owner's jobs only |

Ordinary jobs and notebooks have no network. Confidential computing is in development and switched off.

![Network access for each kind of workload.](docs-site/public/arch-network.svg)

## Tested on

Each of these connected to a hosted server, ran a job, and kept it away from the internet, the cloud provider's credentials and the host's files.

| Machine | Isolation | Notes |
|---|---|---|
| Linux cloud server, x86 and ARM | gVisor | Needs Docker first |
| Linux container host | gVisor | Added as an ordinary Linux machine |
| Linux with hardware virtualisation (KVM) | A VM for each job | |
| Linux with KVM and Firecracker, x86 and ARM | A microVM for each job | Batch jobs only |
| Managed Kubernetes cluster | gVisor | gVisor and network policy set up first |
| Windows Server 2025 with WSL2 | A VM for each job | A one-line job took about 4 minutes |

GPU: tested on one card, an NVIDIA Tesla T4, under gVisor. All three GPU job types ran. Not yet tested: other graphics cards, and Windows 11. Serverless container services are not supported, because they give no access to the host. Macs are used for development.

## Documentation

- [Get started](docs-site/guide/getting-started.md)
- [Why ComputeMesh](docs-site/guide/why.md)
- [How it works](docs-site/guide/how-it-works.md)
- [Run a job](docs-site/guide/run-jobs.md)
- [Share your hardware](docs-site/guide/providers.md)
- [Security](docs-site/guide/security.md), [data protection](docs-site/guide/data-protection.md) and [shared responsibility](docs-site/guide/responsibilities.md)
- [API reference](docs-site/guide/api.md)
- [Host your own](docs-site/guide/hosting.md), using [`deploy/hosted`](deploy/hosted)
- [Product status](docs-site/guide/status.md): what is tested, known problems and what is not built

## Contributing

Bug reports, ideas and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md). Report security problems privately, as described in [SECURITY.md](SECURITY.md).

```sh
go vet ./... && go test ./...
```

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
