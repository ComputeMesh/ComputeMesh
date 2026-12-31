# Supported platforms

You do not have to choose. The command in **Add servers** finds out what the machine is and takes the strongest protection it can run. Only a Kubernetes cluster, Firecracker and an agent inside a container are chosen by hand, under **Kubernetes cluster, or another way to add it**.

## What can be shared

![A Mac or Linux with KVM gives each job a virtual machine. Linux with Docker uses a gVisor sandbox. Otherwise only your own jobs run.](/protection.svg)

| You add | Isolation for partners' work | Shared with partners |
|---|---|---|
| Mac, or Linux with hardware virtualisation (KVM) | A virtual machine for each job | Yes |
| Linux with Docker but no KVM (most cloud servers) | gVisor sandbox | Yes, for consumers who accept this level |
| Linux with KVM, using Firecracker (opt in) | A microVM for each job | Yes, batch jobs only |
| Kubernetes cluster with gVisor and network policy | gVisor sandbox and network rules | Yes, for consumers who accept this level |

Without a virtual machine or gVisor, a machine runs only its owner's jobs.

## Before you start

- **Linux without KVM:** install Docker and start it. The installer adds gVisor.
- **Linux with KVM:** run the installer as an ordinary user with sudo rights, not as root. The virtual machine tool does not run as root, so root gets gVisor instead. In an automated setup with no terminal, install QEMU first.
- **Windows:** see [Windows](#windows-early).

## Firecracker

In **Add servers**, open **Kubernetes cluster, or another way to add it** and choose **Firecracker**. Each job boots its own small virtual machine that has no network device.

- **Needs:** Linux with KVM (`/dev/kvm`), Docker to fetch job images, and `mkfs.ext4`. The installer downloads Firecracker and a guest kernel and checks both against known checksums.
- **Runs:** batch jobs with your own image and command. It does not run notebooks, model endpoints, ready-made job types, rented clusters, GPU jobs or jobs that need a network.
- **Note:** Firecracker runs as the agent's user with its built-in system call filter. Its `jailer`, which adds a further barrier and needs root, is not used yet.

## Container hosts and Kubernetes

- **Container hosts in a cluster service:** add each underlying server as a Linux machine. ComputeMesh does its own scheduling.
- **Kubernetes:** before adding the cluster, install gVisor on its nodes, create a `RuntimeClass` named `gvisor` with the handler `runsc`, and make sure its network plugin enforces `NetworkPolicy`. Without these the cluster runs only your own jobs.
- **Serverless containers:** not supported, because they give no access to the host.

## Windows (early)

The agent runs inside WSL2, the Linux that is built into Windows. In **Add servers**, open **On Windows** and run the command in PowerShell.

- It installs Ubuntu in WSL if needed, and asks you to run the command a second time afterwards.
- With nested virtualisation (usually Windows 11) each job gets a virtual machine. Otherwise it uses gVisor, which needs Docker inside Ubuntu.
- When Ubuntu asks for a user name, create one. The virtual machine tool does not run as root.
- The computer stays connected while you are signed in to Windows.
- Jobs can start slowly: on Windows Server 2025, a one-line job took about 4 minutes. Windows 11 has not been tried.
- Your Windows files are reachable from WSL itself, so share only a computer you control.

## Graphics processors

A Linux machine with an NVIDIA card can offer it to partners at the **Standard** level, using Docker and gVisor. The agent offers the card only if a test container can really use it. It was tested on two cards, an NVIDIA Tesla T4 and an A10G.

The GPU job types ask for 8 GB of memory, and a machine offers half of its own by default. On a machine with 16 GB or less, add `-mem 12000` to the install command. The offer is fixed when the machine is added, so to change it later, remove the machine and add it again.
