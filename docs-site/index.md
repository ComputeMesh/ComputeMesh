---
layout: home
hero:
  name: ComputeMesh
  text: "The computing power you need may already exist"
  tagline: "New servers are expensive and can take months to arrive. Meanwhile, many companies own GPUs and servers that stand idle. ComputeMesh connects the two: owners earn from their hardware, and others start work without buying any."
  image:
    light: /overview.png
    dark: /overview-dark.png
    alt: "The ComputeMesh overview page with example data"
  actions:
    - theme: brand
      text: Get started
      link: /guide/getting-started
    - theme: alt
      text: How it works
      link: /guide/how-it-works
    - theme: alt
      text: Security
      link: /guide/security
features:
  - title: "Files take the direct path"
    details: "On computemesh.io, job files move between the consumer's storage and the machine. They do not pass through the ComputeMesh server."
    link: /guide/data-protection
    linkText: Data protection
  - title: "Isolated jobs"
    details: "Each job gets a fresh virtual machine, or a gVisor sandbox if the consumer allows it, with no network by default."
    link: /guide/security
    linkText: Security
  - title: "Location and latency"
    details: "Require a country or the EU, and set the longest latency you accept."
    link: /guide/placement
    linkText: Location and latency
  - title: "Enforced agreements"
    details: "Providers set hours, job length and a highest price. ComputeMesh checks them before a job starts."
    link: /guide/how-it-works#agreements
    linkText: Agreements
  - title: "Company access control"
    details: "Single sign-on, roles for each person and an activity log for company admins."
    link: /guide/roles
    linkText: Roles and access
  - title: "Open source"
    details: "Read the code under the Apache 2.0 license, or run ComputeMesh on your own server."
    link: /guide/hosting
    linkText: Host your own server
---

## What do you want to do?

| I want to | Start here |
|---|---|
| Get the text out of PDFs | [A complete example](/guide/example) |
| Turn recordings into text on a GPU | [Speech to text](/guide/guide-speech) |
| Run Qwen, an open language model | [Run Qwen](/guide/guide-qwen) |
| Prepare documents for AI search | [Documents for Haystack](/guide/guide-haystack) |
| Run my own Python script | [Run your script on a file](/guide/guide-script) |
| Query a large CSV or Parquet file | [Run SQL on files](/guide/data-tools#run-sql-on-files) |
| Fine-tune or train a model | [Training](/guide/ai#training) |
| Run something for hours without losing work | [Long work that survives a stop](/guide/guide-resume) |
| Work on a machine by hand | [Pods with SSH](/guide/pods) |
| Keep a machine for weeks | [Book a machine](/guide/bookings) |
| Know which of these costs less | [Job, pod or booking](/guide/compare) |
| Earn from idle servers | [Share your hardware](/guide/providers) |
| Share machines inside my own company | [Use it inside your company](/guide/internal-use) |
| Run ComputeMesh myself | [Host your own server](/guide/hosting) |

## One marketplace, three roles

![The operator runs ComputeMesh and connects consumers, who run jobs, with providers, who share hardware. Job files go directly between consumer and provider.](/arch-roles.svg)

### Consumers

Companies that need computing power and do not want to buy servers for it.

- Compare GPUs, memory, location, latency and price
- Pay per second of use, with a one-minute minimum
- Pay nothing when the machine is at fault

Start with [Run a job](/guide/run-jobs).

### Providers

Companies whose GPUs and servers stand idle some of the time.

- Set your own price and conditions
- Accept each company before it can run anything
- Connect a machine with one command

Start with [Share your hardware](/guide/providers).

### The operator

The organisation that runs the platform. It does not need to own any machines.

- Admits companies and approves offers
- Enforces agreements and measures usage
- Keeps a platform fee from each paid job

Start with [Host your own server](/guide/hosting).

## How it works

1. **Connect.** A provider adds a machine with one command and sets its price.
2. **Agree.** A consumer requests access and accepts the conditions. The provider decides.
3. **Run.** The consumer chooses a task and a machine. The result goes to its own storage.
4. **Settle.** Use is billed per second. Each side sees its own costs or earnings.

See [How it works](/guide/how-it-works) and [Architecture and networking](/guide/architecture).

## Run it on your own server

Use your company's idle GPUs and servers yourself, or share them in a closed group of companies you know. Install ComputeMesh on your own server and decide who joins.

### Your rules

You choose who joins and what they may do.

### Your data

Jobs run only on machines you connected, or on those of partners you accepted.

### No license fee

ComputeMesh is open source under the Apache 2.0 license.

See [Use it inside your company](/guide/internal-use).

## Introduction video

<Video />

## What you can run

- **Documents and data.** Text extraction, file conversion, CSV cleaning and hiding personal data.
- **Text and AI.** Embeddings, classification, search by meaning and prompts.
- **Training.** Fine-tune open models such as Qwen, or train models with your own script.
- **Audio, images and video.** Speech to text, image resizing and video conversion.
- **Your own software.** Your container image, as a batch job or as a pod you open with SSH.

The GPU jobs were tested on two cards, an NVIDIA Tesla T4 and an A10G. See [AI workloads](/guide/ai).

## Room for new ideas

- **Try it before you buy.** Test an idea on a real GPU and pay only for the time used.
- **Small teams, serious hardware.** Rent for an hour, or book for months at a fixed price.
- **Get more from what is already built.** Use idle machines before buying new ones.

## Where the project stands

ComputeMesh is an early preview for invited companies. Online payments are not built yet. A machine's owner can technically read job data, so do not send sensitive data to another company's machine.

See [Product status](/guide/status).
