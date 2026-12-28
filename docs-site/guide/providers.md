# Share your hardware

Choose **Add your hardware**, then run the command shown on the machine. It reports its own size and by default offers half.

## What can be shared

| You add | Isolation for partners' work | Shared with partners |
|---|---|---|
| Mac, or Linux with hardware virtualisation (KVM) | A virtual machine for each job | Yes |
| Linux with Docker but no KVM (most cloud servers) | gVisor sandbox | Yes, for customers who accept this level |
| Kubernetes cluster with gVisor and network policy | gVisor sandbox and network rules | Yes, for customers who accept this level |

Without a virtual machine or gVisor, a machine runs only its owner's jobs.

## Before you start

- **Linux without KVM:** install Docker and start it. The installer adds gVisor.
- **Linux with KVM:** run the installer as an ordinary user with sudo rights, not as root. The virtual machine tool does not run as root, so root gets gVisor instead. In an automated setup with no terminal, install QEMU first.
- **Windows:** see [Windows](#windows-early).

## Amazon Web Services

- **EC2:** add it like any Linux machine. For a virtual machine per job, use an instance type that offers nested virtualisation, and switch that on.
- **ECS:** add each EC2 container instance as a Linux machine. ComputeMesh does not use ECS to schedule.
- **EKS:** before adding the cluster, install gVisor on its nodes, create a `RuntimeClass` named `gvisor` with the handler `runsc`, and turn on network policy in the VPC CNI add-on. Without these the cluster runs only your own jobs.
- **Fargate:** not supported, because it gives no access to the host.

## You stay in control

- Accept or end partnerships at any time.
- Keep a machine for your company only.
- Set the hourly price for each machine, as agreed with your customers. Partners can use a machine only once it has a price.
- Limit processors, memory and hours of the day.
- Remove a machine; it disconnects immediately.

The agent reconnects by itself after a network problem and restarts after a reboot.

## Your responsibility

Your company can technically read the data of jobs that run on your machines, and must handle it responsibly.

## Ready-made job images

Leave **Install the ready-made AI job types** ticked when adding hardware. The machine builds the images, with their models inside, so jobs start without downloading them. You can also download your customers' images ahead of time with the agent option `-preload`, followed by image names pinned by digest.

## Graphics processors (not yet tested)

A Linux machine with an NVIDIA card can offer it to partners at the **Standard** level, using Docker and gVisor. The agent offers the card only if a test container can really use it. This has not yet been run on real hardware.

## Reliability

Customers see how often a machine stayed connected through the jobs it took, once it has taken five.

## What the operator can do with your machines

The operator can **block** a machine that misbehaves. It takes no jobs until unblocked, running jobs go back to the queue, and you see the reason on the **Hardware** page. The operator can also **remove** a machine for good.

The operator cannot change your price, make your machine private or shared, or give another company access. Only you do that.

## Location and renewable power

In **Hardware**, open a machine's menu and choose **Location and power** to state its country and whether it runs on renewable power. Customers can choose machines by these. Each machine also measures and shows its round trip to the ComputeMesh server.

Customers who can use your machine may have it time a connection to their public hosts, on port 443. It refuses private addresses. You can switch this off under **Location and power**.

On AWS, Azure and Google Cloud the agent reads its region from the provider and sets the country itself; you cannot change it. Elsewhere you state it. The operator can check a location and mark it **Verified**.

## Windows (early)

The agent runs inside WSL2, the Linux that is built into Windows. In **Add hardware**, open **On Windows** and run the command in PowerShell.

- It installs Ubuntu in WSL if needed, and asks you to run the command a second time afterwards.
- With nested virtualisation (usually Windows 11) each job gets a virtual machine. Otherwise it uses gVisor, which needs Docker inside Ubuntu.
- When Ubuntu asks for a user name, create one. The virtual machine tool does not run as root.
- The computer stays connected while you are signed in to Windows.
- Jobs can start slowly: on Windows Server 2025, a one-line job took about 4 minutes. Windows 11 has not been tried.
- Your Windows files are reachable from WSL itself, so share only a computer you control.
