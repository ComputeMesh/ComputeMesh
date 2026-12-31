# Share your hardware

For companies that own GPUs, servers or other computers and want to earn from the time they stand idle. You set the price and the conditions, and nothing runs until you accept a company.

## Check your machine first

On Linux, these commands tell you what the machine can offer before you add it.

```sh
uname -m                                       # x86_64 or aarch64
nproc; free -h; df -h ~                        # processors, memory and free disk
ls -l /dev/kvm                                 # there: jobs can get their own virtual machine
docker info --format '{{.ServerVersion}}'      # without KVM, Docker is needed
nvidia-smi                                     # with an NVIDIA card: its name and driver
curl -s -o /dev/null -w '%{http_code}\n' https://computemesh.io/healthz    # 200: the server can be reached
```

| You see | What it means |
|---|---|
| No `/dev/kvm` | Partners' jobs run under gVisor. Many cloud servers are like this |
| `/dev/kvm` is there, but belongs to a group you are not in | Add your user to the `kvm` group |
| `nvidia-smi` is not found | Install the card's driver first, then the NVIDIA Container Toolkit |
| Something else than `200` | A firewall may block outgoing HTTPS |

## Which ports are needed

| Port | Direction | From or to | When |
|---|---|---|---|
| TCP 443 | Outgoing | Any address on the internet | Always |
| DNS, port 53 | Outgoing | Your name server | Always |
| One port you choose, usually TCP 22001 | Incoming | The internet | Only to [offer SSH and web apps](#offer-ssh) |
| TCP 26170 | Incoming and outgoing | Only between your own servers, on their private network | Only for [groups](#group-machines-in-one-private-network) |

Normal jobs need no incoming port. ComputeMesh does not use port 22, and never changes your firewall. You set these rules yourself, in the cloud's firewall and in the server's own, and [ComputeMesh checks them](#check-the-network).

## Add servers

Choose **Add servers**, say how many, then run the command shown on each of them. It is the same command for all: for one server it works once, within an hour, and for several it works for that number, within 24 hours. Keep it private, since whoever has it can add a machine to your company. To add many at once, **Do it from your own computer over SSH** shows a loop.

Each server finds out by itself what it is and which protection it can run, reports its own size and by default offers half. If the machine runs on renewable energy, tick that first: consumers then see a green leaf. See [Supported platforms](./platforms) for what each kind of machine needs.

Leave the panel open to follow them: connected, protection chosen, tested, network checked. Then **Set up all together** gives them one price, country and private network group, and shares them. You can do the same later: tick servers in **Hardware** and choose **Set up together**.

**Hardware** shows for each server the one thing to do next, such as **Set a price** or **Open port 22001**.

## Check the network

Open **Manage**, then **Network**. The first check runs by itself when a server is added, and again when you save a new address or port. After you change a firewall, choose **Check again**. It takes up to 20 seconds.

**Incoming.** The ComputeMesh server connects to your server from the internet and shows:

- whether the port for SSH and web apps is open, and whether the address you typed really leads to this server
- whether the server's own SSH, on port 22, is open to everyone
- which programs on the server can be reached. On Linux the agent lists all ports that programs listen on
- whether there is a firewall at all: the agent opens three unused ports, picked at random. If all three can be reached, probably everything is open

**Outgoing.** The agent connects to ComputeMesh and to the places most jobs need: Docker Hub, GitHub's container registry and Hugging Face. If one fails, you see why: the name is not found, a firewall blocks it, or a company proxy replaces the certificate.

**Between your own servers.** For servers in a group you see which others reach this one, and which it reaches.

Where something is wrong, **How to fix it** shows the rule for a cloud firewall and the command for Linux. ComputeMesh only tells you: it changes nothing.

What a check does not do:

- It connects only to the address your server calls from, never to a private one. Without a public address the incoming part is left out, and normal jobs run all the same.
- It tries the listening ports, not all 65,535, and at most 40 of them. Programs that are not in [the short list of well-known services](#offer-ssh) are tried only if a port of the check itself could be reached, because that shows the address is yours.
- It tests over IPv4 or IPv6, whichever your server used to connect.
- The agent makes the outgoing connections. Docker can have proxy settings of its own.
- It is a help, not a full security scan.

## The machine check

Once connected, the agent tests the machine the way a consumer would find it. It does so by itself about once a month, and when you choose **Check again** in **Manage**, **Check and maintenance**.

- It runs a small test job in the same isolation as real jobs, on the graphics card if there is one.
- It writes 256 MB to the disk and deletes it again, and downloads up to 64 MB from the server.
- It waits until no job runs, and takes a few minutes at most.

Partners see **Checked on** with the date and the results. If the test job does not work, you get a message, and the agent tries again the next day. The machine still takes jobs.

The numbers come from the agent on your machine. They help to find faults. They are not a promise of speed, and ComputeMesh does not prove them.

## Let partners test it

In **Manage**, **Sharing and price**, you can tick **Partners can test this machine for free**. It is off until you do.

- Partners start a fixed test of about 15 seconds. They cannot choose what runs, so nobody gets free computing time.
- Each company can test a machine once every 30 days, and only while it is free.
- You are not paid for a test, and pay no fee. While it runs, you see **Free test** at the machine.

## You stay in control

- Accept or end partnerships at any time.
- Keep a machine for your company only.
- Set the hourly price for each machine. A new machine is for your company only, and you can share it once it has a price.
- When you add a machine again, its previous price is filled in for you to confirm.
- Limit processors, memory and hours of the day.
- Take a machine back, or remove it, after a [2 minute countdown](#take-a-machine-back).

The agent reconnects by itself after a network problem and restarts after a reboot.

## What you earn

You receive the price of the time used, minus the platform fee. The app shows your share before you save a price. **Billing** lists what each job earned.

Earnings are recorded, but automatic payouts are not built yet. Agree with the operator how and when you are paid. See [Pricing and billing](./pricing).

## Lend it for longer

Partners can [book a machine](./bookings) for days or months. In **Manage**, **Bookings**, you set a price for each length, and choose whether offers are accepted automatically or wait for you. You can also switch bookings off for a machine.

## Group machines in one private network

If several of your machines stand together, for example in one rack, put them in a group. In **Hardware**, **Groups**, choose **New group**, give it a name and pick the machines. Then choose **Check private network**.

Each machine's agent then connects to all the others at their private addresses. After a few seconds you see for each machine:

- how many of the others it reaches, and which ones not
- the slowest answer time
- the speed to one other machine, measured for one second

If all of them reach each other, partners see that when they [book several machines](./bookings#book-several-machines-together), and machines of one group are chosen together first. Partners never see the group's name or your private addresses.

**What happens on your network.** For up to 2 minutes, each machine opens TCP port 26170 on its private addresses only. Whoever connects must prove that they belong to this check, with a secret that is new each time. Only test data is sent, directly between your machines. Nothing has to be open to the internet. The server passes the private addresses on and deletes them within minutes after the check.

**If a machine is not reached:** is it online, with an up-to-date agent? Allow TCP port 26170 between these machines in their own firewall, for your private network only. An agent that runs in a container cannot take part, because it does not see the machine's network.

**What jobs can do with it.** A partner who booked several of these machines can run [one job on them together](./teams). Its parts talk over an encrypted network that the agents make between them, through the same port 26170. If a firewall blocks it, the job waits, and after a minute the agent's log says so. The job never sees your network, your addresses or your other machines, and different partners cannot reach each other, even in the same group. This needs Linux with Docker and gVisor; the agent tests at its start whether it works.

::: tip Keep these machines apart
A sandbox is a strong wall, not a perfect one. Put machines that run other companies' jobs in their own network, away from your office and other systems, and let them reach each other through port 26170 only.
:::

## Your company profile

In **Marketplace**, **Your offer**, state your company's name, country, city, website, contact address and description. A company that only runs jobs finds this under **Company profile**.

- **A change is published once both sides accept it.** What you change waits for the operator. What the operator corrects, such as a misspelt name, waits for you.
- Until then others see the old details. You see old and new side by side, and can take your own change back.
- The company name is what others see. The short name, which identifies the company, stays the same. A name that another company has, or that looks the same, is refused.
- Machines, prices, partnerships and your place in the marketplace are not affected while a change waits.

## Invite companies

You can invite the companies you want to work with, instead of waiting for requests. In **Marketplace**, **Your offer**, enter a company's short name under **Invite a company** and save.

1. The invited company is told once, in ComputeMesh and by email if the server sends email.
2. It reads your conditions and accepts or declines.
3. When it accepts, it is your partner at once and can run jobs on the machines you offer. You do not answer again, and you are told.

**Check the name first**, because access starts as soon as the company accepts. Ask the company for its short name: it finds it in **Marketplace**, **Your offer**, under **About your company**.

- Invitations go out once the operator has approved your offer.
- Remove a name before it is accepted, and the invitation is gone. A company that has accepted is a partner: end the partnership to stop it. That ends the invitation too.
- **We cannot tell you whether a name exists**, because that would show who else is here.

## Choose who can find you

By default every company on the server sees your offer and can ask for access. If you want to hear only from companies you choose, select **Only companies I invite**.

For all others you do not appear: no profile, no machines, also not without your name, and no notice when a machine is free. A request they send anyway is answered as if you did not exist.

- **The list is private.** Only your company's admins see it. An invited company does not learn who else is on it. Whoever runs the server's database could technically read it.
- **Partners keep their access**, and a company that has already asked still sees you until you answer.
- A change works at once and needs no new approval by the operator.

## Show your logo

In **Marketplace**, **Your offer**, a company admin can upload a logo as PNG or JPEG. Once the operator has approved it, partners and companies that look for capacity see it on your card and on each of your machines. Use only a logo that belongs to your company.

## Show a data centre certificate

If your machines stand in a certified data centre, open **Marketplace**, **Your offer**, **Data centre certificate**. Enter the certificate, who issued it, its number, the data centre and the last day it is valid. The operator looks it up. Then your card shows **Checked data centre** with these details, until that day.

The badge says that the operator found this certificate. It does not certify your company, ComputeMesh or a single machine.

## Changing a price

- A **lower** price applies to the next job.
- A **higher** price needs each partner's approval. They keep paying the old price until they accept it.
- Partners are notified of every change, and when a job of theirs loses your machine.

## Take a machine back

You can have your machine back at any time, 2 minutes after you choose **Take back**. Partners' jobs then move to other machines, and your own jobs go on.

Where the operator has switched on [On demand jobs](./run-jobs#on-demand-and-spot), you also choose for each machine how you lend it, in **Manage**:

- **On demand:** jobs run to their end when you take the machine back. The machine also takes Spot jobs, which give way. You can set a lower price for them.
- **Spot:** the machine takes Spot jobs only, so you can always have the machine back in 2 minutes.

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

## See what is running

**Hardware** shows which machines are in use, by which partner, and when the job ends at the latest. **Take back** and **Remove machine** tell you first what happens to that job and whether you are paid for it. You do not see a job's name, command or files in the app.

## Offer SSH

Consumers can open a shell in their own [pods](./pods) on your machine, and the [web apps](./web-apps) in them where the operator has switched those on. It is off until you say how to reach it. Under **Manage**, **Network**, a machine is one of three kinds:

| Kind | Who can connect | Needs |
|---|---|---|
| **Private** | Nobody. All other jobs run normally | Nothing |
| **Public, restricted** | Only the [addresses each consumer lists](./pods#who-can-connect) for their job. A job without a list does not start here | A public address and one open port |
| **Public, open** | Any address may try, unless the consumer lists some. The job's SSH key or a sign-in is still needed | A public address and one open port |

The agent checks the address of every connection before anything else, and closes the others at once. It does this for its own port only: it does not change the machine's firewall, and does not protect other services on the machine.

1. Open **Manage**, then **Network**. It shows the machine's public address, and whether that address is its own or a router's.
2. Choose **Public, restricted** or **Public, open**. Then choose **Use** next to the address, or enter a host name, and a **port** from 1024 to 65535.
3. Allow that port in your firewall.
4. To let partners use it, tick **Offer it to partners**, then save. The port is checked at once.

For [the check](#check-the-network), the agent opens the port for a few seconds and the ComputeMesh server connects to it once. It also tries port 22, and those of a short list of well-known services that the agent finds running: Windows file sharing, databases, remote desktops, Docker, Kubernetes, notebooks and Ollama.

ComputeMesh needs only the one port you chose: SSH and web apps in jobs share it. It does not use the machine's own SSH server, and gives nobody access to it. If port 22 is open to the internet and you do not need that, close it.

- Apart from a check, the port is open only while a pod runs. It accepts only that pod's key, or people allowed to open its web app. Both use the same port.
- People who connect see the address you entered.
- Without a public address, or behind a home or office router, choose **Private**. The machine still runs other jobs.

## Location and renewable power

Open **Manage**, then **Energy and location**, to state a machine's country and whether it runs on renewable power. Consumers can choose machines by these. A machine on renewable power shows a green leaf. ComputeMesh does not check the statement, so tick it only if you can show it. Each machine also measures and shows its round trip to the ComputeMesh server.

Consumers who can use your machine may have it time a connection to their public hosts, on port 443. It refuses private addresses. You can switch this off in the same place.

On cloud servers the agent can read its region from the provider and sets the country itself; you cannot change it. Elsewhere you state it. The operator can check a location and mark it **Verified**.

## Ready-made job images

Leave **Install the ready-made AI job types** ticked when adding hardware. The machine builds the images, with their models inside, so jobs start without downloading them. This takes several minutes. The machine is online meanwhile and takes each kind of job as soon as its image is ready. You can also download your consumers' images ahead of time with the agent option `-preload`, followed by image names pinned by digest.

## Reliability

Consumers see how often a machine stayed connected through the jobs it took, once it has taken five.

## What the operator can do with your machines

The operator can **block** a machine that misbehaves. It takes no jobs until unblocked, running jobs go back to the queue, and you see the reason on the **Hardware** page. The operator can also **remove** a machine for good.

The operator cannot change your price, make your machine private or shared, or give another company access. Only you do that.

## Your responsibility

Your company can technically read the data of jobs that run on your machines, and must handle it responsibly.
