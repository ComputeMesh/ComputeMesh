---
aside: false
pageClass: wide-page
---

# Why ComputeMesh

**The computing power you need may already exist.** New servers are expensive and can take months to arrive. Meanwhile, many companies own GPUs and servers that stand idle.

ComputeMesh is a marketplace that connects the two:

- **Providers** earn from hardware they already own. They decide on the price, the conditions and who may use it.
- **Consumers** get capacity without buying it. They pay only for the time used, on machines of companies they chose.
- **Both** work under terms that they accepted and that the platform checks. Neither has to build access, isolation or usage billing.

## Room for new ideas

- **Try it before you buy.** Test an idea on a real GPU and pay only for the time used, at least one minute.
- **Small teams, serious hardware.** Rent for an hour, or [book](./bookings) for months at a price you agree on.
- **Get more from what is already built.** Use idle machines before buying new ones.
- **Open source.** Read the code, run it yourself, and build on it.

What you can rent depends on what providers offer at the time.

## Run work close to where it is needed

The farther a machine is from you, the longer every request takes. Distance adds up in interactive work such as notebooks, and in jobs that read many small files.

A large cloud has a limited number of regions. A partner's machine can be in your city or your country. ComputeMesh shows you how far each machine is and lets you set a limit.

![A job that needs the EU, under 50 milliseconds and a virtual machine is matched to two nearby machines. A distant machine is filtered out. The figures are examples.](/arch-placement.svg)

- **Measured, not guessed.** Each machine reports how long a connection takes to open, from your browser's route, your storage, or a place you name.
- **A limit you set.** With a longest allowed latency, a job never starts on a machine that is farther away or not yet measured.
- **A location you choose.** Require a country, or EU only. Each machine shows whether that comes from its cloud provider, its owner or an operator's check.
- **A record of what happened.** Every new run shows the machine, its location, its protection level and the latency at the time.

::: tip When nearby helps, and when it does not
You gain only if a partner machine really is closer than your alternative. Notebooks pass through the ComputeMesh server, so its location counts too. For a long batch job, a few milliseconds make no difference.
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
| Service guarantees | Yours to build | Published | None yet |
| Managed databases and other services | No | Yes | No |

ComputeMesh does not replace a public cloud. It is for work that benefits from a partner you trust, a nearby machine or capacity that would otherwise sit idle.

## Current limits

ComputeMesh is an early preview. A machine's owner can read the data of jobs that run on it, so do not send sensitive data to another company's machine. We have not benchmarked it against public clouds. See [Product status](/guide/status).
