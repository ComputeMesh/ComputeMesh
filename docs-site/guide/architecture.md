---
aside: false
pageClass: wide-page
---

# Architecture and networking

ComputeMesh has one **control plane** that consumers and machines both connect to. Jobs run on the provider's own hardware.

## Overview

![Consumers and provider machines both connect to the ComputeMesh control plane. The agent runs each job in its own virtual machine or sandbox. Job files go directly between the consumer's storage and the machine.](/arch-overview.svg)

| Component | What it does |
|---|---|
| API and web server | Web app, API, file storage and live sessions |
| Scheduler | Gives each job to a machine that meets its rules |
| Billing and policy | Usage, credit, prices and partnerships |
| Database | PostgreSQL: accounts, jobs, leases and billing records |
| Sign-in | Single sign-on with OpenID Connect |
| Agent | A small program on each provider machine that runs jobs. Not to be confused with an AI agent, which is a job |

## Design principles

| Principle | How |
|---|---|
| Nothing connects into a provider | The agent opens every connection. Only [SSH](./provider-machines#offer-ssh), if the owner offers it, comes in |
| Nothing is shared between jobs | A fresh environment, deleted afterwards |
| No access unless needed | Normal jobs have no network |
| Failure is expected | A lost machine's job returns to the queue; a job whose own program fails does not |

## How a machine connects

The agent always starts the connection. The server never connects to a machine, so **no inbound port, public address or VPN to the machine is needed**. The machine only has to reach the server.

The one exception is optional. An owner who [offers SSH](./provider-machines#offer-ssh) opens one port, and consumers connect to their own pods through it.

- A one-time token enrolls the machine. It gets no work until a company admin approves it by comparing a number. It gets its own credential, and a certificate when the encrypted port is on.
- The agent checks in every 10 seconds and asks for work. After a job it asks again at once.
- If the network drops, it keeps retrying and reconnects by itself.
- Removing a machine rejects its credential, and the agent stops.

## What happens to a job

![The nine steps of a job between the consumer, their storage, ComputeMesh and the provider machine.](/arch-job.svg)

The diagrams show [signal-only mode](./hosting#signal-only), as on computemesh.io. A self-hosted server can also carry files and logs itself:

![Where job data goes in each mode, and what the server holds.](/arch-data.svg)

A job is held by a **lease** that the agent keeps renewing. If a machine disappears, the lease expires and the job goes back to the queue. After three attempts the job is marked failed. A job whose own program fails is marked failed at once.

## Placement

A job is given only to a machine that meets all of its rules: permission to use it, size, protection level, location and latency. See [Why ComputeMesh](/guide/why).

![Placement filters machines by location and latency. The figures are examples.](/arch-placement.svg)

## Live sessions

On a self-hosted server, a [notebook](./notebooks) is relayed by the server. The machine accepts no inbound connection for it.

![The browser reaches the server, which checks the session and relays it over a connection opened by the agent to a notebook that has no network.](/arch-session.svg)

In production, notebooks need [their own domain](./hosting#notebooks-in-production). Interactive work on computemesh.io uses [SSH](./pods), which goes straight to the machine.

## Network isolation

![Jobs, notebooks and pods reach nothing by default. AI agents and CI builds, on your own machines only, have full access. Rented clusters reach the internet but not private networks. Only pods with SSH accept incoming connections.](/arch-network.svg)

- **Jobs and notebooks** run with networking switched off. The agent moves files in and out for them. The machine itself still downloads the container image.
- **Jobs on [several machines together](./teams)** get one network card that leads to the agent only. The agents carry its packets over TLS 1.3, directly between the machines of that job. Each run has new keys, which never leave the machine; the server passes on their fingerprints.
- **Pods with SSH** accept connections on one port that the machine's owner opens, with the job's key only.
- **Web apps in pods** use that same port, over HTTPS and only for people the job's company allows.
- **AI agents and CI builds** can reach everything the machine can, so they are limited to your own machines.
- **Rented clusters** are blocked from private networks. From another computer, `mesh kube` reaches one through the server over a connection the machine opens; `kubectl` encrypts it all the way to the cluster.
- **Kubernetes providers** need a network plugin that enforces network policies. The agent tests this before accepting work.

## Connections and firewall rules

| From | To | Purpose |
|---|---|---|
| Browser, command line, MCP | Server | Use the product |
| Browser | Sign-in service | Log in |
| Server | Sign-in service, database | Verify users, store records |
| Server | GitHub or GitLab | Find and report builds |
| Agent | Server | Check in, take jobs |
| Agent | Consumer's storage | Fetch the input, write the result |
| Consumer's computer | Machine, one port | SSH, only where the owner offers it |
| Machine | Image registries | Download container images |

## Encrypted agent connections

The operator can open a second port that only machines use, so it can face the internet while the web app stays private.

```sh
MESH_AGENT_LISTEN=:8443
MESH_AGENT_HOSTS=mesh.example.com   # names or addresses machines will use
```

- Traffic uses TLS 1.3 with the server's own certificate authority.
- The command in **Add servers** carries that authority's fingerprint, so a new machine will not talk to an impostor.
- Each machine creates its own private key and receives its own certificate. A stolen machine token is useless without it.
- Open only this port in the firewall.

Machines added before the port was turned on keep their old connection; add them again to move them. Importing a Kubernetes cluster does not use this port yet. Certificates last five years, and a machine renews its own in the last year.

::: warning The web app
The web app and its API listen only on the server itself and do not encrypt traffic. To let people reach them from elsewhere, put a TLS proxy in front.
:::
