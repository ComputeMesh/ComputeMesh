---
layout: home
hero:
  name: ComputeMesh
  text: "Run AI jobs on GPUs from companies you trust"
  tagline: "Use partners' idle GPUs for prompts, speech to text and video. Choose them by latency, location and price."
  actions:
    - theme: brand
      text: Get started
      link: /guide/getting-started
    - theme: alt
      text: Why ComputeMesh
      link: /guide/why
    - theme: alt
      text: Architecture
      link: /guide/architecture
features:
  - title: "Low latency by choice"
    details: "See how far each machine is from you or your data, set a limit, and run on a partner nearby."
  - title: "Isolated by design"
    details: "Each job gets a fresh virtual machine, or a gVisor sandbox if you allow it, with no network by default."
  - title: "No servers to buy"
    details: "Use partners' idle capacity, billed per second with a one-minute minimum. Or earn from your own."
---

## Watch: what is ComputeMesh?

[![Watch the video: What is ComputeMesh? (80 seconds, on YouTube)](/video.jpg)](https://youtu.be/jFyblS-k2bs)

## GPU and AI workloads

- **GPU jobs.** Answering prompts, speech to text and video conversion are ready to run, or bring your own container. The three ready-made jobs were tested on one card, an NVIDIA Tesla T4, under gVisor.
- **Other AI jobs.** Ready-made embeddings, or your own AI container.
- **AI agents.** Run your agent once or keep it always on. Agents that need the internet run only on your own machines, not a partner's.

See [AI workloads and agents](/guide/ai).

## How it works

1. **Connect.** A provider adds a machine with one command.
2. **Agree.** The two companies accept the terms and become partners.
3. **Run.** Choose a task and a machine. Your data goes from your storage to the machine and back.

::: info
Early preview: online payments are not built. A machine's owner can read job data, so do not send sensitive data to another company's machine. See [Product status](/guide/status).
:::
