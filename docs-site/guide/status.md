# Product status

ComputeMesh is an **early preview**. A preview runs at computemesh.io; it is not ready for customer data. Companies register and the operator approves them.

## Working and tested

- Accounts, companies and the partner marketplace
- Jobs in virtual machines (Mac) and under gVisor (Linux cloud server)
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

- Windows through WSL2 (written, never run on Windows)
- Always-on agents on your own machines (tested with a stand-in runtime)
- Hosting on a server with `deploy/hosted` (the server and proxy started locally; sign-in setup not yet verified)
- Using a rented cluster from another computer (tested with a stand-in cluster, not yet with `kubectl` on a real one)
- Streaming answers from endpoints (tested with a stand-in model server, not a real model in a virtual machine)
- Email notifications (tested with a test server, not with a real mail provider)
- Virtual machines on Linux with KVM
- Sharing Docker hosts and Kubernetes clusters
- CI builds against a real repository
- GPU tasks, including GPUs shared with partners under gVisor
- Checking a result on a second machine
- Enforcing a longest latency on a real job, and measuring latency to your own storage
- Cloud region detection
- Connecting the customer's own storage (tested with an S3-compatible server, not with Amazon S3 itself)

## Not built yet

- A production-ready hosted service (backups, monitoring and a security review)
- Online payments
- Confidential level
