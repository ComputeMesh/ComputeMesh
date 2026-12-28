# Product status

ComputeMesh is an **early preview**. A preview runs at computemesh.io; it is not ready for customer data. Companies join by invitation from the operator.

## Working and tested

- Accounts, companies and the partner marketplace
- Jobs in virtual machines (Mac, and Linux with KVM on EC2)
- Jobs under gVisor (Linux on EC2, x86 and ARM, including an Amazon ECS node)
- Sharing a Kubernetes cluster (Amazon EKS with gVisor and network policy)
- Hosting with `deploy/hosted`, which runs the preview at computemesh.io
- Prices and per-second billing with prepaid credit
- Access keys for AI assistants
- Renting a cluster
- Encrypted agent connections, tested on one computer
- Splitting a job into parts
- Notebooks (JupyterLab) in the browser
- Choosing machines by location and latency, and seeing where each job ran
- Model endpoints and cached models (tested with a small stand-in model, not a real language model)
- Company registration, approval, team management and suspension
- Notifications, activity log, job limits, monitoring and signed agent updates

## Built, not fully verified

- Windows through WSL2 (tried on Windows Server 2025, not Windows 11; a one-line job took about 4 minutes)
- Always-on agents on your own machines (tested with a stand-in runtime)
- Using a rented cluster from another computer (tested with a stand-in cluster, not yet with `kubectl` on a real one)
- Streaming answers from endpoints (tested with a stand-in model server, not a real model in a virtual machine)
- Email notifications (the preview sends through Amazon SES; delivery to a real inbox is not yet confirmed)
- CI builds against a real repository
- GPU tasks, including GPUs shared with partners under gVisor
- Checking a result on a second machine
- Enforcing a longest latency on a real job, and measuring latency to your own storage
- Cloud region detection
- Connecting the customer's own storage (tested with an S3-compatible server, not with Amazon S3 itself)

## Known problems

- On virtual machine hosts, a job's time limit includes starting the virtual machine, so a very short limit can fail a job before it runs.
- A job that runs out of time or memory is tried three times, and the message does not always say why.
- On a Linux machine with KVM, the installer can only install QEMU when it has a terminal. In automated setups, install it first.
- On gVisor machines, a job's log can include messages from downloading its image.

## Not built yet

- A production-ready hosted service (backups, monitoring and a security review)
- Online payments
- Confidential level
- Firecracker microVMs (KVM machines use QEMU)
