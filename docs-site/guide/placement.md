---
aside: false
pageClass: wide-page
---

# Location, latency and energy

Your rules decide which machines may run a job. A machine must match all of them.

![A job that needs the EU, under 50 milliseconds and a virtual machine is matched to two nearby machines. A distant machine is filtered out. The figures are examples.](/arch-placement.svg)

## Latency

**Latency from** chooses where latency is measured from, in the deploy window and under **Marketplace**, Machines:

- **My browser**: the time from you to the server and on to the machine.
- **My storage**: from the machine to your connected storage.
- A place you add under **Places…**: a public host that answers on port 443. A company has at most 5, managed by its admins.

Machines measure how long a connection takes to open; nothing is sent. Figures are refreshed about every 5 minutes, and every minute while a machine runs a job. **Longest latency allowed** keeps a job off machines that are farther away or not yet measured. A running job's page charts the latency.

**Location** can be a country or **EU only**. Each machine shows where its country comes from: its cloud provider, its owner, or an operator's check. A location that is not verified is not proof that data stays there.

## Location and renewable power

In the deploy window you can require a **Location**: the job runs only on machines in that country. **Prefer renewable power** makes the job wait up to 2 minutes for a machine on renewable power, then run on any machine.

Country and power are stated by each machine's owner and are not verified. A green leaf marks a machine whose owner states renewable power. The energy and CO₂ shown on a job's page are estimates from its size and run time, not measurements. CO₂ is calculated at about 475 g per kWh, roughly the world's average electricity, for every machine.
