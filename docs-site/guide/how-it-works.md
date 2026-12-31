---
aside: false
pageClass: wide-page
---

# How it works

ComputeMesh is a marketplace for computing power between companies. **Providers** offer hardware, **consumers** run jobs on it, and an **operator** runs the platform between them. [Provider, consumer and operator](./participants) explains the three roles.

## From first contact to first job

![The six steps below, with what the provider, the operator and the consumer do in each.](/first-job.svg)

1. **The provider adds a machine** and sets its hourly price. One command installs a small program, the agent, which connects to ComputeMesh and waits for work.
2. **The provider publishes a company profile.** The operator reviews it before it appears in the marketplace.
3. **The consumer requests access.** It accepts the provider's terms. When the provider accepts too, the two companies are partners.
4. **The consumer runs a job.** They choose a task, add a file, pick a size, and choose a machine or let ComputeMesh choose. You can require a [location and a longest latency](./placement).
5. **The result comes back.** It is written to the consumer's storage, and the machine is released.
6. **The time is billed.** The consumer pays from its credit, and the provider earns the price minus the platform fee. See [Pricing and billing](./pricing).

## Company profiles

In **Marketplace**, a company admin fills in **Your offer** (**Company profile** if you only run jobs): a description, legal name, website, location and contact email. A preview shows the card others see. Companies that see your offer, and providers you ask for capacity, see it. ComputeMesh does not check any of it.

## Agreements

A provider can set terms that a company accepts before it uses the provider's machines:

| Term | What ComputeMesh enforces |
|---|---|
| Hours and days (UTC) | Jobs start only then |
| Longest job | A job with a longer time limit does not start |
| Highest hourly price | A machine priced above it takes no jobs from that partner |
| Countries | Only machines the provider listed in those countries |
| Virtual machine isolation | Only machines with a virtual machine |

The provider can add a written note, for conditions that software cannot check.

- Both companies accept the same copy, and ComputeMesh keeps it with the date and the person on each side.
- A change to the provider's terms applies to new partners at once. A company that is a partner already keeps what it agreed to until its admin [accepts the new terms](./provider-offer#set-conditions). The partnership goes on.
- Terms are checked when a job starts. A job that is running is not stopped.
- A job that waits because of an agreement says which limit holds it back.

The agreement records these terms. It does not replace a contract between the two companies, and it is not legal advice.

## What happens during a job

![The nine steps of a job between the consumer, their storage, ComputeMesh and the provider machine.](/arch-job.svg)

The agent only makes outgoing connections, so a provider does not open any incoming port, unless they choose to offer SSH. If a machine stops responding, its job goes back to the queue, and is given up after three attempts.
