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
5. **The result comes back.** The customer downloads the output and logs, and the machine is released.

## What happens during a job

![The steps of a job between the customer, ComputeMesh and the provider machine.](/arch-job.svg)

The agent only makes outgoing connections, so a provider does not open any incoming port. If a machine stops responding, its job goes back to the queue, and is given up after repeated failures.
