# Product status

ComputeMesh is an **early preview**. A preview runs at computemesh.io; it is not ready for customer data. Companies join by invitation from the operator.

## Working and tested

- Accounts, companies and the partner marketplace
- Jobs in virtual machines (Mac, and Linux with KVM)
- Jobs in Firecracker microVMs (Linux with KVM, x86 and ARM)
- Jobs under gVisor (Linux servers, x86 and ARM, including a container host)
- Sharing a Kubernetes cluster (with gVisor and network policy)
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

## Known problems

- On virtual machine hosts, a job's time limit includes starting the virtual machine, so a very short limit can fail a job before it runs.
- A job that runs out of time or memory is tried three times, and the message does not always say why.
- On a Linux machine with KVM, the installer can only install QEMU when it has a terminal. In automated setups, install it first.
- On gVisor machines, a job's log can include messages from downloading its image.

## Not built yet

- A production-ready hosted service (backups, monitoring and a security review)
- Online payments
- Confidential level
- The Firecracker jailer, and notebooks or endpoints on microVM machines
