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
- [Bookings](./bookings) of one or several machines, with a price list and automatic acceptance, tested with simulated time. No company has completed a real booking yet
- The [machine check](./providers#the-machine-check), on a computer with Docker, and on a server with a graphics card
- The [free test of a machine](./run-jobs#test-a-machine-for-free), on a computer with Docker
- [Company profile changes](./providers#your-company-profile) that both sides accept
- [Planned maintenance](./providers#plan-maintenance), low credit messages, waiting for a free machine, data centre certificates and the public status page
- S3 storage, tested with two S3 servers and a real cloud bucket, also for a folder of files. Azure Blob Storage was tested with Microsoft's emulator only, and Google Cloud Storage not yet with a real account
- [SQL on files](./data-tools#run-sql-on-files)
- GPU jobs and the [templates for PyTorch, vLLM and fine-tuning](./run-jobs#templates-for-ai-frameworks), on two cards, an NVIDIA Tesla T4 (ready-made jobs only) and an NVIDIA A10G
- That [nothing of one customer is left](./security#what-is-left-after-a-job) for the next, in files, memory and the graphics card's memory
- Renting a cluster
- [CI/CD builds](./integrations#ci-cd) from a private project on a self-hosted GitLab
- Encrypted agent connections, tested on one computer
- Splitting a job into parts
- Running a folder of files as a job group, tested with two machines on one computer
- Notebooks (JupyterLab) in the browser
- [Web apps in pods](./web-apps), on container machines and virtual machines, with a test certificate authority
- Choosing machines by location and latency, and seeing where each job ran
- Model endpoints and cached models (tested with a small stand-in model, not a real language model)
- Company registration, approval, team management and suspension
- Notifications, activity log, job limits, monitoring and signed agent updates

## Known problems

- On virtual machine hosts, a job's time limit includes starting the virtual machine, so a very short limit can fail a job before it runs.
- On a Linux machine with KVM, the installer can only install QEMU when it has a terminal. In automated setups, install it first.
- On gVisor machines, a job's log can include messages from downloading its image.

## Not built yet

- A production-ready hosted service (monitoring and an outside security review)
- Online payments
- [Confidential jobs](./confidential): built, but switched off until they are tested on real hardware
- The Firecracker jailer, and notebooks or endpoints on microVM machines
