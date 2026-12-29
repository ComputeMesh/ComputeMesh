---
aside: false
pageClass: wide-page
---

# Why ComputeMesh

Many companies own computers that are idle for much of the day. Others need more computing power for a few hours, or need it **close to their users and data**. ComputeMesh connects the two.

## Run work close to where it is needed

The farther a machine is from you, the longer every request takes. Distance adds up in interactive work such as notebooks, and in jobs that read many small files.

A large cloud has a limited number of regions. A partner's machine can be in your city, your country or your industry park. ComputeMesh shows you how far each machine is and lets you set a limit.

![A job with the rules "EU only, under 50 milliseconds" is matched to nearby partner machines. A distant machine is filtered out. The figures are examples.](/arch-placement.svg)

- **Measured, not guessed.** Each machine reports how long a connection takes to open, from your browser's route, your storage, or a place you name.
- **A limit you set.** With a longest allowed latency, a job never starts on a machine that is farther away or not yet measured.
- **A location you choose.** Require a country, or EU only. Each machine shows whether that comes from its cloud provider, its owner or an operator's check.
- **A record of what happened.** Every new run shows the machine, its location, its protection level and the latency at the time.

::: tip When nearby helps, and when it does not
You gain only if a partner machine really is closer than your alternative. Notebooks pass through the ComputeMesh server, so the server's location counts too. For a long batch job, a few milliseconds make no difference.
:::

## Benefits

### If you need computing power

| Benefit | What it means |
|---|---|
| No hardware to buy | Add capacity when you need it |
| Partners you choose | Work runs only on your own machines and on companies you have both agreed with |
| Proximity | Choose machines by latency and country |
| Pay for time used | Billed per second, at least one minute. You do not pay when the machine is at fault |
| Isolation | A fresh virtual machine or sandbox for each job, with no network by default |
| Simple to use | Web app, command line, CI/CD and AI assistants |

### If you have hardware

| Benefit | What it means |
|---|---|
| Earn from idle time | You set the price and accept each partner |
| No firewall changes | The agent only connects outwards. Offering SSH is optional and needs one open port |
| You stay in control | Limit what you share, and remove a machine at any time |

## How it compares

| | Buying servers | Public cloud | ComputeMesh |
|---|---|---|---|
| Cost before first use | High | None | None |
| Where it runs | Your site | The provider's regions | Wherever your partners are |
| Who operates the machine | You | A large provider | A company you chose |
| Service guarantees | Yours to build | Published | **None yet** |
| Managed databases and other services | No | Yes | No |

ComputeMesh does not replace a public cloud. It is for work that benefits from a partner you trust, a nearby machine or capacity that would otherwise sit idle.

## Before you rely on it

ComputeMesh is an early preview. A machine's owner can read the data of jobs that run on it, so do not send sensitive data to another company's machine. We have not benchmarked it against public clouds. See [Product status](/guide/status).
