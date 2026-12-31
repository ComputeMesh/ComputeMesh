# Manage your machines

Take a machine back, plan maintenance, offer SSH, and let several machines work together. All of this is under **Hardware**.

## See what is running

**Hardware** shows which machines are in use, by which partner, and when the job ends at the latest. **Take back** and **Remove machine** tell you first what happens to that job and whether you are paid for it. You do not see a job's name, command or files in the app.

## Take a machine back

You can have your machine back at any time, 2 minutes after you choose **Take back**. Partners' jobs then move to other machines, and your own jobs go on.

Where the operator has switched on [On demand jobs](./run-jobs#on-demand-and-spot), you also choose for each machine how you lend it, in **Manage**:

- **On demand:** jobs run to their end when you take the machine back. The machine also takes Spot jobs, which give way. You can set a lower price for them.
- **Spot:** the machine takes Spot jobs only, so you can always have the machine back in 2 minutes.

![Program warned at the start, volume saved 20 to 75 seconds before the end, machine free after two minutes, job started again on another machine.](/take-back.svg)

Nothing disappears without warning. You and the companies that use the machine see the same countdown of 120 seconds.

| You choose | Spot jobs of others | On demand jobs of others | Your own jobs |
|---|---|---|---|
| **Take back** | Stop after the countdown | Run to their end | Keep running, and new ones start |
| **Remove machine** | Stop after the countdown | Stop after the countdown | Stop after the countdown |

- No new jobs from others start once the countdown begins.
- Jobs that stop go back in the queue. You are not paid for those runs.
- A [booked](./bookings) machine is different: taking it back or removing it breaks the booking. ComputeMesh asks you first.
- During the countdown you can change your mind with **Keep sharing** or **Keep machine**. A machine you took back can be shared again at any time. A removed one has to be added again.
- Please take back, rather than remove, a machine that is running an On demand job for a partner.

## Plan maintenance

For new disks, updates or a move, open **Manage**, **Check and maintenance**, and announce when the work starts and ends.

- Announce it at least 24 hours and at most 90 days before. It can last from 10 minutes to 72 hours.
- Partners who can use the machine, and a company that booked it, get a message, and see it on the machine.
- [Spot](./run-jobs#on-demand-and-spot) jobs still start until 10 minutes before. On demand jobs start only if their time limit fits.
- Every job that still runs stops when the maintenance begins, On demand jobs too. It goes back in the queue, and you are not paid for that run.
- Afterwards the machine takes jobs again by itself. A booking goes on, but you are not paid for the time the machine was away.

To have the machine sooner, [take it back](#take-a-machine-back).

## Offer SSH

Consumers can open a shell in their own [pods](./pods) on your machine, and the [web apps](./web-apps) in them where the operator has switched those on. It is off until you say how to reach it. Under **Manage**, **Network**, a machine is one of three kinds:

| Kind | Who can connect | Needs |
|---|---|---|
| **Private** | Nobody. All other jobs run normally | Nothing |
| **Public, restricted** | Only the [addresses each consumer lists](./pods#who-can-connect) for their job. A job without a list does not start here | A public address and one open port |
| **Public, open** | Any address may try, unless the consumer lists some. The job's SSH key or a sign-in is still needed | A public address and one open port |

The agent checks the address of every connection before anything else, and closes the others at once. It does this for its own port only: it does not change the machine's firewall, and does not protect other services on the machine.

1. Open **Manage**, then **Network**. It shows the machine's public address, and whether that address is its own or a router's.
2. Choose **Public, restricted** or **Public, open**. The address the agent found is filled in, with port 22001. You can enter a host name instead, and another **port** from 1024 to 65535.
3. Allow that port in your firewall.
4. To let partners use it, tick **Offer it to partners**, then save. The port is checked at once.

For [the check](./providers#check-the-network), the agent opens the port for a few seconds and the ComputeMesh server connects to it once. It also tries port 22, and those of a short list of well-known services that the agent finds running: Windows file sharing, databases, remote desktops, Docker, Kubernetes, notebooks and Ollama.

ComputeMesh needs only the one port you chose: SSH and web apps in jobs share it. It does not use the machine's own SSH server, and gives nobody access to it. If port 22 is open to the internet and you do not need that, close it.

- Apart from a check, the port is open only while a pod runs. It accepts only that pod's key, or people allowed to open its web app. Both use the same port.
- People who connect see the address you entered.
- Without a public address, or behind a home or office router, choose **Private**. The machine still runs other jobs.

## Group machines in one private network

If several of your machines stand together, for example in one rack, put them in a group. In **Hardware**, **Groups**, choose **New group**, give it a name and pick the machines. Then choose **Check private network**.

Each machine's agent then connects to all the others at their private addresses. After a few seconds you see for each machine:

- how many of the others it reaches, and which ones not
- the slowest answer time
- the speed to one other machine, measured for one second

If all of them reach each other, partners see it on each of these machines, such as "Group 48213 · 4 servers connected · 9.4 Gbit/s measured on 3 May", and can [book several of them together](./bookings#book-several-machines-together). The number is random. You find it next to your own name for the group, so you know which one a partner means. Partners never see the group's name or your private addresses.

**What happens on your network.** For up to 2 minutes, each machine opens TCP port 26170 on its private addresses only. Whoever connects must prove that they belong to this check, with a secret that is new each time. Only test data is sent, directly between your machines. Nothing has to be open to the internet. The server passes the private addresses on and deletes them within minutes after the check.

**If a machine is not reached:** is it online, with an up-to-date agent? Allow TCP port 26170 between these machines in their own firewall, for your private network only. An agent that runs in a container cannot take part, because it does not see the machine's network.

**What jobs can do with it.** A partner who booked several of these machines can run [one job on them together](./teams). Its parts talk over an encrypted network that the agents make between them, through the same port 26170. If a firewall blocks it, the job waits, and after a minute the agent's log says so. The job never sees your network, your addresses or your other machines, and different partners cannot reach each other, even in the same group. This needs Linux with Docker and gVisor; the agent tests at its start whether it works.

::: tip Keep these machines apart
A sandbox is a strong wall, not a perfect one. Put machines that run other companies' jobs in their own network, away from your office and other systems, and let them reach each other through port 26170 only.
:::

## What the operator can do with your machines

The operator can **block** a machine that misbehaves. It takes no jobs until unblocked, running jobs go back to the queue, and you see the reason on the **Hardware** page. The operator can also **remove** a machine for good.

The operator cannot change your price, make your machine private or shared, or give another company access. Only you do that.
