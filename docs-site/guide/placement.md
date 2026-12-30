---
aside: false
pageClass: wide-page
---

# Location, latency and energy

Your rules decide which machines may run a job. A machine must match all of them.

![A job that needs the EU, under 50 milliseconds and a virtual machine is matched to two nearby machines. A distant machine is filtered out. The figures are examples.](/arch-placement.svg)

## Latency

**Latency from** sets where latency is measured from. You find it in the deploy window, and under **Marketplace, Machines you can use**:

- **My browser**: the time from you to the server and on to the machine.
- **My storage**: from the machine to your connected storage.
- **A place you add**: a public host that answers on port 443. A company has at most 5, managed by its admins.

Machines measure how long a connection takes to open; nothing is sent. Figures are refreshed about every 5 minutes, and every minute while a machine runs a job. A running job's page charts the latency.

With **Longest allowed**, a job does not start on a machine that is farther away or not yet measured.

## Location

Under **Location**, choose a country or **EU only**. The job then runs only on machines there. Each machine shows where its country comes from:

| Source | Meaning |
|---|---|
| Cloud provider | The agent read the region from the cloud the machine runs in |
| Owner | The machine's owner stated it. ComputeMesh does not check it |
| Verified | The operator checked it |

A location that is not verified is not proof that data stays there.

## Renewable power

**Prefer renewable power** makes a job wait up to 2 minutes for a machine on renewable power, then run on any machine. A green leaf marks a machine whose owner states that it uses renewable power. ComputeMesh does not check this.

The energy and CO₂ on a job's page are estimates from its size and running time, not measurements. CO₂ is calculated at about 475 g per kWh for every machine, roughly the world's average electricity.
