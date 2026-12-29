---
aside: false
pageClass: wide-page
---

# How it works

ComputeMesh connects two kinds of company. A company can be both.

| | Provider | Customer |
|---|---|---|
| Has | Computers that are idle some of the time | Work that needs computing power |
| Does | Adds machines and accepts partners | Runs jobs on partner machines |
| Money | Sets the price and earns from it | Pays for the time used |

## From first contact to first job

1. **The provider adds a machine.** One command installs a small program, the agent, which connects to ComputeMesh and waits for work.
2. **The provider publishes a company profile.** The platform operator reviews it before it appears in the marketplace.
3. **The customer requests capacity.** Both company admins accept the terms, and the two companies become partners.
4. **The customer runs a job.** They choose a task, add a file, pick a size, and choose a machine or let ComputeMesh choose. You can require a [location and a longest latency](/guide/why).
5. **The result comes back.** It is written to the customer's storage, and the machine is released.

## Company profiles

In **Marketplace**, a company admin can fill in **Company profile**: legal name, website, location, contact email and a description. Companies that see your offer, and providers you ask for capacity, see it. ComputeMesh does not check any of it.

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
- A change to the provider's terms applies to new partners only. To move to new terms, end the partnership and request again.
- Terms are checked when a job starts. A job that is running is not stopped.
- A job that waits because of an agreement says which limit holds it back.

Like data spaces such as Catena-X, providers set terms, customers accept them, and the platform enforces them. ComputeMesh does not implement the Catena-X or Gaia-X standards and is not certified by them. An agreement here is not legal advice.

## What happens during a job

![The nine steps of a job between the customer, their storage, ComputeMesh and the provider machine.](/arch-job.svg)

The agent only makes outgoing connections, so a provider does not open any incoming port, unless they choose to offer SSH. If a machine stops responding, its job goes back to the queue, and is given up after three attempts.
