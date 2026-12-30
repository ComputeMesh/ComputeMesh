---
layout: home
hero:
  name: ComputeMesh
  text: "Run AI jobs on GPUs from companies you trust"
  tagline: "Use partners' idle capacity, close to you and at an agreed price. Keep your job files between your own storage and the machine."
  image:
    light: /overview.png
    dark: /overview-dark.png
    alt: "The ComputeMesh overview page with example data"
  actions:
    - theme: brand
      text: Get started
      link: /guide/getting-started
    - theme: alt
      text: Architecture
      link: /guide/architecture
    - theme: alt
      text: Security
      link: /guide/security
features:
  - title: "Your data takes the direct path"
    details: "On computemesh.io, job files move between your storage and the machine. They do not pass through the ComputeMesh server."
    link: /guide/data-protection
    linkText: Data protection
  - title: "Close to you"
    details: "See how far each machine is, set a limit, and require a country or the EU."
    link: /guide/placement
    linkText: Location and latency
  - title: "Isolated by design"
    details: "Each job gets a fresh virtual machine, or a gVisor sandbox if you allow it, with no network by default."
    link: /guide/security
    linkText: Security
  - title: "No servers to buy"
    details: "Use partners' idle capacity, billed per second with a one-minute minimum. Or earn from your own."
    link: /guide/pricing
    linkText: Pricing
---

## Who takes part

![The operator runs ComputeMesh and connects consumers, who run jobs, with providers, who share hardware. Job files go directly between consumer and provider.](/arch-roles.svg)

- **Providers** own the hardware: GPUs, processors and memory. They set the price and accept each consumer.
- **Consumers** need computing power. They choose a machine, run jobs and pay for the time used.
- **The operator** runs ComputeMesh. It admits companies, enforces their agreements and keeps the billing.

See [Provider, consumer and operator](/guide/participants).

## GPU and AI workloads

- **GPU jobs.** Answering prompts, speech to text and video conversion are ready to run, or bring your own container. The three ready-made jobs were tested on one card, an NVIDIA Tesla T4, under gVisor.
- **Other AI jobs.** Ready-made embeddings, or your own AI container.
- **AI agents.** Run your agent once or keep it always on. Agents that need the internet run only on your own machines, not a partner's.

See [AI workloads and agents](/guide/ai).

## Architecture at a glance

![Consumers and provider machines both connect to the ComputeMesh control plane. Job files go directly between the consumer's storage and the machine.](/arch-overview.svg)

See [Architecture and networking](/guide/architecture).

## How it works

1. **Connect.** A provider adds a machine with one command.
2. **Agree.** The two companies accept the terms and become partners.
3. **Run.** Choose a task and a machine. Your data goes from your storage to the machine and back.

## Introduction video

<Video />

::: info
Early preview: online payments are not built. A machine's owner can read job data, so do not send sensitive data to another company's machine. See [Product status](/guide/status).
:::
