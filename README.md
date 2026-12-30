<p align="center"><img src="docs-site/public/logo.svg" width="72" alt=""></p>

<h1 align="center">ComputeMesh</h1>

<p align="center"><strong>The open-source marketplace for computing power between companies</strong></p>

<p align="center">
  <a href="#try-it-in-one-minute">Try it</a> ·
  <a href="docs-site/guide/getting-started.md">Get started</a> ·
  <a href="#screenshots">Screenshots</a> ·
  <a href="#architecture">Architecture</a> ·
  <a href="https://docs.computemesh.io">Documentation</a> ·
  <a href="docs-site/guide/security.md">Security</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

<p align="center">
  <a href="https://github.com/ComputeMesh/ComputeMesh/actions/workflows/test.yml"><img src="https://github.com/ComputeMesh/ComputeMesh/actions/workflows/test.yml/badge.svg?branch=main" alt="Tests"></a>
  <a href="https://github.com/ComputeMesh/ComputeMesh/actions/workflows/security.yml"><img src="https://github.com/ComputeMesh/ComputeMesh/actions/workflows/security.yml/badge.svg?branch=main" alt="Security checks"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache_2.0-blue" alt="License: Apache 2.0"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/ComputeMesh/ComputeMesh" alt="Go version"></a>
  <a href="CONTRIBUTING.md"><img src="https://img.shields.io/badge/contributions-welcome-blue" alt="Contributions welcome"></a>
  <img src="https://img.shields.io/badge/status-early_preview-orange" alt="Status: early preview">
</p>

<details>
<summary><strong>Contents</strong></summary>

- [Who takes part](#who-takes-part)
- [Try it in one minute](#try-it-in-one-minute)
- [Screenshots](#screenshots)
- [What you can do](#what-you-can-do)
- [Architecture](#architecture)
- [Documentation](#documentation)
- [Community](#community)
- [Contributing](#contributing)
- [License](#license)

</details>

**The computing power you need may already exist.** New servers are expensive and can take months to arrive. Meanwhile, many companies own GPUs and servers that stand idle. ComputeMesh connects the two: owners earn from their hardware, and others start work without buying any.

A provider adds a machine with one command and sets its price. A consumer picks a machine by GPU, location, latency and price, and pays per second. Both companies agree before anything runs, and each job runs isolated from the machine and from other jobs.

<p align="center"><a href="https://youtu.be/jFyblS-k2bs"><img src="docs-site/public/video.jpg" width="720" alt="Watch the video: What is ComputeMesh? (80 seconds, on YouTube)"></a></p>
<p align="center"><sub>Watch on YouTube · 80 seconds</sub></p>

- **Both sides agree first.** The provider sets the price and conditions and accepts each consumer.
- **Isolated by design.** Each partner's job runs in its own virtual machine, or in a sandbox if the consumer accepts that.
- **Files go direct.** On computemesh.io, job files move between the consumer's storage and the machine, not through ComputeMesh.
- **Room for new ideas.** Test an idea on a real GPU before buying one, or book a machine for months at a fixed price.
- **Yours to run.** Open source under Apache 2.0. Use the hosted preview or host your own.

## Who takes part

![The operator runs ComputeMesh and connects consumers, who run jobs, with providers, who share hardware. Job files go directly between consumer and provider.](docs-site/public/arch-roles.svg)

| Provider | Consumer | Operator |
|---|---|---|
| Owns hardware: GPUs, processors, memory | Needs computing power | Runs the ComputeMesh server |
| Sets the price and accepts each consumer | Chooses a machine and runs jobs | Admits companies, enforces agreements, keeps the billing |
| Earns from capacity that would sit unused | Pays per second of use | Keeps a platform fee |

One company can be both provider and consumer. See [the three roles in detail](docs-site/guide/participants.md).

## Try it in one minute

You need only [Go](https://go.dev/dl/) 1.26.5 or later. The demo simulates jobs and keeps nothing.

```sh
git clone https://github.com/ComputeMesh/ComputeMesh.git
cd ComputeMesh
go run ./cmd/demo        # open the link it prints
```

### Run a real server with Docker

```sh
docker compose up -d --build --wait      # the first time takes several minutes
docker compose exec api cat /home/mesh/.computemesh/api.key    # your sign-in key
```

Open [http://localhost:8080](http://localhost:8080), sign in with the key and choose **Add hardware**. Only your own computer can reach it. [More about the local setup](docs-site/guide/try-it.md).

To use the hosted preview at [computemesh.io](https://computemesh.io), which is by invitation, [open an issue](https://github.com/ComputeMesh/ComputeMesh/issues) asking for access. Issues are public, so leave out private details.

> [!WARNING]
> ComputeMesh is an early preview. It has had no outside security review, and online payments are not built. A machine's owner can read the data of jobs that run on it, so do not send sensitive data to another company's machine.

## Screenshots

<table>
  <tr><th width="50%">Overview</th><th width="50%">Marketplace</th></tr>
  <tr>
    <td><picture><source media="(prefers-color-scheme: dark)" srcset="internal/web/static/screens/overview-dark.png"><img src="internal/web/static/screens/overview.png" alt="The overview: free capacity, running jobs, earnings and daily charts"></picture></td>
    <td><picture><source media="(prefers-color-scheme: dark)" srcset="internal/web/static/screens/market-dark.png"><img src="internal/web/static/screens/market.png" alt="The marketplace: machines of other companies with their prices"></picture></td>
  </tr>
  <tr><th>Jobs</th><th>Hardware</th></tr>
  <tr>
    <td><picture><source media="(prefers-color-scheme: dark)" srcset="internal/web/static/screens/jobs-dark.png"><img src="internal/web/static/screens/jobs.png" alt="The list of jobs and their state"></picture></td>
    <td><picture><source media="(prefers-color-scheme: dark)" srcset="internal/web/static/screens/hardware-dark.png"><img src="internal/web/static/screens/hardware.png" alt="The company's own machines"></picture></td>
  </tr>
</table>
<p align="center"><sub>The companies and figures are examples</sub></p>

## What you can do

| | |
|---|---|
| **Run jobs** | Ready-made tasks for documents, text, AI, media and SQL on files, or your own container |
| **Use GPUs** | Speech to text, prompts and video conversion, tested on an NVIDIA Tesla T4 and an A10G. Templates for PyTorch, vLLM and fine-tuning |
| **See what you get** | Each machine shows when it was last checked and the results, planned maintenance, and a data centre certificate if the operator looked one up |
| **Wait for a machine** | Get one message when a machine you need is free |
| **Work interactively** | Pods with your own `ssh`, and web apps opened in the browser. Both connect straight to the machine |
| **Choose where it runs** | By country, EU only, latency and highest price |
| **Book for longer** | Keep a partner's machine for days or months. Pay the provider's price, or offer your own once |
| **Share hardware** | Mac, Linux, Docker hosts and Kubernetes. You set the price, the conditions and who may use it |
| **Work as a company** | Single sign-on, teams, roles, partnerships, per-second billing and an activity log |
| **Automate** | API, command line, CI/CD on your own machines, and AI assistants through MCP |

Some features work only on a server you host yourself, or are switched off by default. See [feature availability](docs-site/guide/availability.md) and [what is tested](docs-site/guide/status.md).

## Architecture

![Consumers reach the ComputeMesh control plane through the web console, command line or API. An agent at the provider site connects out to it and runs each job in its own virtual machine or sandbox.](docs-site/public/arch-overview.svg)

| Component | What it does |
|---|---|
| Server (Go) | Web app, API, scheduler and billing |
| PostgreSQL | Accounts, jobs, leases and billing records |
| Keycloak | Sign-in with OpenID Connect |
| Agent (Go) | Runs on each machine and executes jobs |

### How a job runs

![The steps of a job, from the request to the result.](docs-site/public/arch-job.svg)

In signal-only mode, which computemesh.io uses, job files go directly between the consumer's storage and the machine. Names, sizes, prices, storage keys and the logs you choose to keep still pass through ComputeMesh. See [data protection](docs-site/guide/data-protection.md).

### Isolation

| Machine | How jobs are isolated | Partners' jobs |
|---|---|---|
| Mac, or Linux with KVM | A virtual machine for each job | Yes |
| Linux with Docker and gVisor | gVisor sandbox | Only if the consumer accepts this level |
| Kubernetes with gVisor and enforced network policy | gVisor sandbox and network rules | Only if the consumer accepts this level |
| Linux with KVM and Firecracker | A microVM for each job, batch jobs only | Yes |
| Plain Docker or Kubernetes | Shared kernel | No, the owner's jobs only |

Ordinary jobs and notebooks have no network. Confidential computing is in development and switched off.

[Supported platforms](docs-site/guide/platforms.md) lists what each system needs.

## Documentation

- [Get started](docs-site/guide/getting-started.md)
- [Why ComputeMesh](docs-site/guide/why.md)
- [How it works](docs-site/guide/how-it-works.md) and [a complete example](docs-site/guide/example.md)
- [Run a job](docs-site/guide/run-jobs.md), or [compare job, pod and booking](docs-site/guide/compare.md)
- Guides: [speech to text on a GPU](docs-site/guide/guide-speech.md), [your Python script](docs-site/guide/guide-script.md), [long work that survives a stop](docs-site/guide/guide-resume.md)
- [Book a machine](docs-site/guide/bookings.md)
- [One job on several machines](docs-site/guide/teams.md)
- [Share your hardware](docs-site/guide/providers.md)
- [Security](docs-site/guide/security.md), [security questions](docs-site/guide/security-questions.md), [data protection](docs-site/guide/data-protection.md) and [shared responsibility](docs-site/guide/responsibilities.md)
- [API reference](docs-site/guide/api.md)
- [Host your own](docs-site/guide/hosting.md), using [`deploy/hosted`](deploy/hosted)
- [Product status](docs-site/guide/status.md): what is tested, known problems and what is not built
- [Release notes](docs-site/guide/releases.md)

## No telemetry

ComputeMesh does not report how you use it. A server you host sends us nothing, and neither do its agents.

## Community

- **Missing something?** [Request a feature or an improvement](https://github.com/ComputeMesh/ComputeMesh/issues/new?template=idea.yml)
- **Questions and problems:** [open an issue](https://github.com/ComputeMesh/ComputeMesh/issues/new/choose)
- **Try the hosted preview:** [computemesh.io](https://computemesh.io)
- **Cite it:** choose **Cite this repository** on GitHub, or use [CITATION.cff](CITATION.cff)

## Contributing

Bug reports, ideas and pull requests are welcome, also as a first contribution. [CONTRIBUTING.md](CONTRIBUTING.md) explains the setup, the tests and where things are. Report security problems privately, as described in [SECURITY.md](SECURITY.md).

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
