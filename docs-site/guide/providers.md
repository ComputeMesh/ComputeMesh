# Share your hardware

For companies that own GPUs, servers or other computers and want to earn from the time they stand idle. You set the price and the conditions, and nothing runs until you accept a company.

![Five steps: add servers, they are checked, set a price, choose who may use them, earn.](/provider-path.svg)

This page takes you to a connected and checked server. [Your offer and partners](./provider-offer) covers who can find and use it, and [Manage your machines](./provider-machines) covers daily work: taking a machine back, maintenance, SSH and groups.

## Check your machine first

On Linux, these commands tell you what the machine can offer before you add it.

```sh
# Processor type: x86_64 or aarch64
uname -m
# Processors, memory and free disk
nproc; free -h; df -h ~
# If this exists, each job can get its own virtual machine
ls -l /dev/kvm
# Without KVM, Docker is needed
docker info --format '{{.ServerVersion}}'
# With an NVIDIA card: its name and driver
nvidia-smi
# 200 means that the server can be reached
curl -s -o /dev/null -w '%{http_code}\n' https://computemesh.io/healthz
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
| One port you choose, usually TCP 22001 | Incoming | The internet | Only to [offer SSH and web apps](./provider-machines#offer-ssh) |
| TCP 26170 | Incoming and outgoing | Only between your own servers, on their private network | Only for [groups](./provider-machines#group-machines-in-one-private-network) |

![A server needs outgoing HTTPS and DNS. One incoming port is for SSH and web apps only, and port 26170 is only between your own servers.](/provider-ports.svg)

Normal jobs need no incoming port. ComputeMesh does not use port 22, and never changes your firewall. You set these rules yourself, in the cloud's firewall and in the server's own, and [ComputeMesh checks them](#check-the-network).

## Add servers

Choose **Add servers** and describe them. The choices are the same for all servers of one command:

| Choice | What it does |
|---|---|
| How many | One command adds up to 50 servers |
| What they are | A server, a [Kubernetes cluster, an agent in a container or Firecracker](./platforms) |
| Group name | Optional, for servers in one private network. They join the group when you approve them |
| Tags | Optional, up to 5 of your own words for the servers, separated by commas, such as `training, big-memory`. You can change them later under **Manage**, **Details and location** |
| How much each may share | **Everything** is recommended for servers with nothing else to do: 5% of the memory, at least 1 GB, stays for the system. **Half** suits servers you also use yourself. Or set **My own limit**. A server never offers more than it has |
| Only at certain hours | Optional, a start and an end such as 22:00 to 07:00, every day, in the server's own time zone. Jobs start only in these hours; one that started before the end runs on until it is done. Such servers cannot be [booked](./bookings) |

What consumers see of a server, once you share it:

| They see | They do not see |
|---|---|
| CPUs, memory, disk and graphics card, as the agent reports them | The server's name |
| Your tags, country and renewable energy | The group name |
| Price, protection and speed test | The hours you set |
| Which of your servers are connected, and how fast | Its address, unless they use SSH or a web app on it |

If your company is listed in the marketplace, companies that may see your offer can open it and compare the servers that are online: hardware, price, protection, latency and speed test. They cannot start anything on them, and they do not see machine numbers, your tags or which servers are connected. Those are for companies you accepted as partners. Your tags stand apart from the hardware, under **Provider tags** and with a dashed outline, so nobody takes them for facts: a server you tag `big-gpu` still shows the graphics card its agent found, or none.

The amount is fixed when a server is added. To change it, remove the server and add it again.

Choose **Next**. Then run the command shown on each of them. It is the same command for all: for one server it works once, within an hour, and for several it works for that number, within 4 hours. Keep it private. If it got into the wrong hands, choose **Cancel this command**. To add many at once, **Do it from your own computer over SSH** shows a loop.

**Approve each new server.** It shows a number of six digits on its own screen and waits. A company admin compares it with the number under **Hardware** and chooses **Approve**, for one server or for all that wait. Until then it gets no jobs, no data and no place in the marketplace. If you do not know a server, choose **Remove**: somebody else has your command. An access key cannot approve, so a leaked key is not enough either.

![The command is run on a server, the server waits and shows a number, an admin compares the number and approves it, and only then it gets jobs.](/approve.svg)

Each server finds out by itself what it is and which protection it can run, and reports its own size. If the machine runs on renewable energy, tick that first: consumers then see a green leaf. See [Supported platforms](./platforms) for what each kind of machine needs.

The next step follows them: connected, protection chosen, tested. You can close the window meanwhile. Then **Set price and share**, or **Set up all together** for several, gives them one price, country and private network group, and shares them. The last step, **Network**, shows what the network check found on each server and what to change in your firewall. You can do the same later: tick servers in **Hardware** and choose **Set up together**.

**Hardware** shows for each server the one thing to do next, such as **Set a price** or **Open port 22001**.

## Add many servers with your own tools

Adding a server is one ordinary command, so any tool that runs commands on your servers can do it. This example is for Ansible:

```yaml
- hosts: gpu_servers
  tasks:
    - name: Add this server to ComputeMesh
      ansible.builtin.shell: "{{ computemesh_command }}"
      args:
        creates: "{{ ansible_facts.env.HOME }}/.computemesh/agent.json"
      register: added
      no_log: true
    - name: Number to compare in the web app before you approve
      ansible.builtin.debug:
        msg: "{{ (added.stdout ~ added.stderr) | regex_search('number is [0-9 ]+') }}"
      when: added is changed
```

- `computemesh_command` is the command from **Add servers** with ` -yes` at the end, so that it asks nothing. Keep it in Ansible Vault.
- The user on the servers needs `sudo` without a password and access to Docker. Install Docker, and for graphics cards the driver and the NVIDIA Container Toolkit, first.
- Servers with KVM also need QEMU installed and the user in the `kvm` group beforehand. Without them they get the lower protection, gVisor.
- One command adds up to 50 servers within 4 hours. Make another one for more.
- For servers that are created automatically, put the command in their start script, for example with Terraform. Whoever can read that script, or Terraform's state, can read the command.

Then approve the servers under **Hardware**, tick them, and choose **Set up together** for price, country and sharing. Approval stays with a person on purpose.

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
- It tries the listening ports, not all 65,535, and at most 40 of them. Programs that are not in [the short list of well-known services](./provider-machines#offer-ssh) are tried only if a port of the check itself could be reached, because that shows the address is yours.
- It tests over IPv4 or IPv6, whichever your server used to connect.
- The agent makes the outgoing connections. Docker can have proxy settings of its own.
- It is a help, not a full security scan.

## The machine check

Once connected, the agent tests the machine the way a consumer would find it. It does so by itself about once a month, and when you choose **Check again** in **Manage**, **Check and maintenance**.

- It runs a small test job in the same isolation as real jobs, on the graphics card if there is one.
- It writes 256 MB to the disk and deletes it again, and downloads up to 64 MB from the server.
- It waits until no job runs, and takes a few minutes at most.

Companies that can open your offer see a health line on each machine: whether the last check passed and when, the download and disk speed it found, and how often the machine stayed connected during jobs. Latency is separate: it is measured all the time while the server is online. If the test job does not work, you get a message, and the agent tries again the next day. The machine still takes jobs.

The numbers come from the agent on your machine. They help to find faults. They are not a promise of speed, and ComputeMesh does not prove them.

## Uptime and load

Open **Manage**, **Uptime and load** on a machine.

- **Online** is how much of the last 30 days the machine was connected, with a bar for each day in UTC. Consumers who can see the machine see it too. It appears after 7 days.
- [Maintenance you announce](./provider-machines#plan-maintenance), and time in which this server itself did not work, count neither for nor against you.
- **Load** shows CPU, memory, disk and graphics card in the last 24 hours. Only your company sees it. The agent measures once a minute on Linux; other systems show the disk space only.

The graphs describe the whole machine. They never say which programs run or what a job does. Uptime tells what happened before and is not a promise.

## You stay in control

- Accept or end partnerships at any time.
- Keep a machine for your company only.
- Set the hourly price for each machine. A new machine is for your company only, and you can share it once it has a price.
- When you add a machine again, its previous price is filled in for you to confirm.
- Limit processors, memory and hours of the day.
- Take a machine back, or remove it, after a [2 minute countdown](./provider-machines#take-a-machine-back).

The agent reconnects by itself after a network problem and restarts after a reboot.

## What you earn

You receive the price of the time used, minus the platform fee. The app shows your share before you save a price. **Billing** lists what each job earned.

Earnings are recorded, but automatic payouts are not built yet. Agree with the operator how and when you are paid. See [Pricing and billing](./pricing).

## Ready-made job images

Leave **Prepare the ready-made AI jobs** ticked when adding servers. These are the jobs that consumers start from a form, such as speech to text or reading documents. A server without them still runs jobs that bring their own container. The machine builds the images, with their models inside, so jobs start without downloading them. This takes several minutes. The machine is online meanwhile and takes each kind of job as soon as its image is ready. You can also download your consumers' images ahead of time with the agent option `-preload`, followed by image names pinned by digest.

## Location and renewable power

Open **Manage**, then **Details and location**, to see what the agent found, and to state a machine's country and whether it runs on renewable power. Consumers can choose machines by these. A machine on renewable power shows a green leaf. ComputeMesh does not check the statement, so tick it only if you can show it. Each machine also measures and shows its round trip to the ComputeMesh server.

Consumers who can use your machine may have it time a connection to their public hosts, on port 443. It refuses private addresses. You can switch this off in the same place.

On cloud servers the agent can read its region from the provider and sets the country itself; you cannot change it. Elsewhere you state it. The operator can check a location and mark it **Verified**.

## Your responsibility

Your company can technically read the data of jobs that run on your machines, and must handle it responsibly.
