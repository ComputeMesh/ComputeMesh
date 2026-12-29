# Share your hardware

Choose **Add your hardware**, then run the command shown on the machine. It reports its own size and by default offers half.

## What can be shared

| You add | Isolation for partners' work | Shared with partners |
|---|---|---|
| Mac, or Linux with hardware virtualisation (KVM) | A virtual machine for each job | Yes |
| Linux with Docker but no KVM (most cloud servers) | gVisor sandbox | Yes, for customers who accept this level |
| Linux with KVM, using Firecracker (opt in) | A microVM for each job | Yes, batch jobs only |
| Kubernetes cluster with gVisor and network policy | gVisor sandbox and network rules | Yes, for customers who accept this level |

Without a virtual machine or gVisor, a machine runs only its owner's jobs.

## Before you start

- **Linux without KVM:** install Docker and start it. The installer adds gVisor.
- **Linux with KVM:** run the installer as an ordinary user with sudo rights, not as root. The virtual machine tool does not run as root, so root gets gVisor instead. In an automated setup with no terminal, install QEMU first.
- **Windows:** see [Windows](#windows-early).

## Firecracker

Choose **Linux with Firecracker** in **Add your hardware**. Each job boots its own small virtual machine that has no network device.

- **Needs:** Linux with KVM (`/dev/kvm`), Docker to fetch job images, and `mkfs.ext4`. The installer downloads Firecracker and a guest kernel and checks both against known checksums.
- **Runs:** batch jobs with your own image and command. It does not run notebooks, model endpoints, ready-made job types, rented clusters, GPU jobs or jobs that need a network.
- **Note:** Firecracker runs as the agent's user with its built-in system call filter. Its `jailer`, which adds a further barrier and needs root, is not used yet.

## Container hosts and Kubernetes

- **Container hosts in a cluster service:** add each underlying server as a Linux machine. ComputeMesh does its own scheduling.
- **Kubernetes:** before adding the cluster, install gVisor on its nodes, create a `RuntimeClass` named `gvisor` with the handler `runsc`, and make sure its network plugin enforces `NetworkPolicy`. Without these the cluster runs only your own jobs.
- **Serverless containers:** not supported, because they give no access to the host.

## You stay in control

- Accept or end partnerships at any time.
- Keep a machine for your company only.
- Set the hourly price for each machine, as agreed with your customers. A new machine is for your company only; you can share it once it has a price. When you add a machine again, its previous price is filled in for you to confirm.
- Limit processors, memory and hours of the day.
- Remove a machine; it disconnects immediately.

The agent reconnects by itself after a network problem and restarts after a reboot.

## Take a machine back

Need your hardware? Choose **Reclaim…** in the machine's menu.

- **Interruptible** jobs of other companies get a 10 minute notice, then stop and go back in the queue.
- **Guaranteed** jobs run to their end.
- No new jobs from others start until you choose **Give back to sharing**. Your own company's jobs still run.

You are not paid for a run that was interrupted. In **Manage**, you can set a lower price for interruptible jobs.

## Your responsibility

Your company can technically read the data of jobs that run on your machines, and must handle it responsibly.

## Ready-made job images

Leave **Install the ready-made AI job types** ticked when adding hardware. The machine builds the images, with their models inside, so jobs start without downloading them. You can also download your customers' images ahead of time with the agent option `-preload`, followed by image names pinned by digest.

## Graphics processors

A Linux machine with an NVIDIA card can offer it to partners at the **Standard** level, using Docker and gVisor. The agent offers the card only if a test container can really use it. It was tested on one card, an NVIDIA Tesla T4: answering prompts, speech to text and video conversion all ran.

The GPU job types ask for 8 GB of memory, and a machine offers half of its own by default. On a machine with 16 GB or less, add `-mem 12000` to the install command. The offer is fixed when the machine is added, so to change it later, remove the machine and add it again.

## Reliability

Customers see how often a machine stayed connected through the jobs it took, once it has taken five.

## What the operator can do with your machines

The operator can **block** a machine that misbehaves. It takes no jobs until unblocked, running jobs go back to the queue, and you see the reason on the **Hardware** page. The operator can also **remove** a machine for good.

The operator cannot change your price, make your machine private or shared, or give another company access. Only you do that.

## Location and renewable power

In **Hardware**, open a machine's menu and choose **Location and power** to state its country and whether it runs on renewable power. Customers can choose machines by these. A machine on renewable power shows a green leaf. ComputeMesh does not check the statement, so tick it only if you can show it. Each machine also measures and shows its round trip to the ComputeMesh server.

Customers who can use your machine may have it time a connection to their public hosts, on port 443. It refuses private addresses. You can switch this off under **Location and power**.

On cloud servers the agent can read its region from the provider and sets the country itself; you cannot change it. Elsewhere you state it. The operator can check a location and mark it **Verified**.

## Windows (early)

The agent runs inside WSL2, the Linux that is built into Windows. In **Add hardware**, open **On Windows** and run the command in PowerShell.

- It installs Ubuntu in WSL if needed, and asks you to run the command a second time afterwards.
- With nested virtualisation (usually Windows 11) each job gets a virtual machine. Otherwise it uses gVisor, which needs Docker inside Ubuntu.
- When Ubuntu asks for a user name, create one. The virtual machine tool does not run as root.
- The computer stays connected while you are signed in to Windows.
- Jobs can start slowly: on Windows Server 2025, a one-line job took about 4 minutes. Windows 11 has not been tried.
- Your Windows files are reachable from WSL itself, so share only a computer you control.

## Offer SSH

Customers can open a shell in their own [pods](./run-jobs#pods-with-ssh) on your machine. It is off until you say how to reach it.

1. Open the machine's **Share** dialog and open **Optional: SSH access**.
2. Enter the machine's **public IP address or host name**, and a **port** from 1024 to 65535.
3. Allow that port in your firewall. Behind a router, also forward it to the machine.
4. To let partners use it, tick the box, then save.

- The port is open only while a pod runs, and accepts only that pod's key.
- People who connect see the address you entered.
- Without a public address, leave the field empty. The machine still runs other jobs.

## Changing a price

- A **lower** price applies to the next job.
- A **higher** price needs each partner's approval. They keep paying the old price until their admin accepts it.
- Partners are notified of every change, and when a job of theirs loses your machine.
\n