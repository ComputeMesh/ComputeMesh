# ComputeMesh

Weeks 3-4 of the MVP plan, plus leases and retries.

**Trusted code only.** The Docker runtime shares the host kernel. Do not run anyone else's jobs until Kata replaces it.

## Try the dashboard

    go run ./cmd/demo

Open the link it prints. Nothing to install; jobs are simulated. Data is deleted when you stop it.

The real API serves the same dashboard at http://127.0.0.1:8080, signed in with `MESH_API_KEY`.

## Run it for real (macOS)

    brew install colima docker postgresql@17
    colima start
    brew services start postgresql@17
    "$(brew --prefix postgresql@17)/bin/createdb" mesh

    export DATABASE_URL=postgres://localhost/mesh MESH_API_KEY=$(openssl rand -hex 16)
    go run ./cmd/api

    # Open http://127.0.0.1:8080, sign in with MESH_API_KEY, choose "Add your hardware"
    # and run the command it shows in a second terminal.

    # third terminal, with the same MESH_API_KEY
    docker pull alpine
    echo hello > in.txt
    go run ./cmd/mesh submit -image "$(docker inspect -f '{{index .RepoDigests 0}}' alpine)" \
      -input in.txt -- sh -c 'tr a-z A-Z < /in/input > /out/result'
    go run ./cmd/mesh status 1
    go run ./cmd/mesh output 1

A job reads `/in/input` and writes `/out/result`. `mesh pause` stops the current job and hands it back.

## Sharing a Mac

    brew install lima
    go run ./cmd/agent -server URL -enroll TOKEN

On macOS the default is `-runtime vm`: each job gets a new VM with no host folders, which is deleted afterwards. Any container image pinned by registry digest and any command work. `-runtime docker` is for your own trusted code.

Limits of the VM runtime: the VM has network access to fetch the image (the job's container does not, but code that escaped the container could reach your local network and services on your Mac); job disk is capped at the VM's 10 GB, not at `disk_mb`; one job at a time. Tested on an Intel Mac only.

## GPUs (experimental, never run on a GPU)

On Linux with NVIDIA drivers and the NVIDIA Container Toolkit: `agent -runtime docker -gpu 1`, and submit with `mesh submit -gpu 1`. This is plain Docker, so your own trusted jobs only. Running other people's GPU jobs needs Kata with VFIO passthrough, which is not built.

## Use from an AI assistant (MCP)

Open **AI assistants** in the app, create an access key, and run the commands shown. They download the MCP program and connect it to Claude Code; other MCP clients use the JSON shown.

Each key has a role:

| Role | Tools |
|---|---|
| Viewer | list_machines, job_status, job_result, job_logs, get_billing, list_partners |
| Jobs (default) | list_machines, job_status, job_result, job_logs, submit_job, cancel_job |
| Manager (company admin or personal provider) | all of the above, set_machine_price, set_machine_sharing (deploy tools only if the account deploys jobs) |

No role manages partnerships, adds or removes machines, adds credit or handles keys. A key keeps working until revoked, even if its creator leaves the company. At most 10 jobs per session. The assistant can upload local files you allow it to, so review its tool calls.

## Job types

Embeddings, PDF text, OCR, Python scripts, CSV cleaning, classification, output comparison and 720p video, without choosing an image. `mesh map` splits a line-based input into parallel jobs (command line only; CSV fields with line breaks are not supported). Install once per Mac, with the agent stopped:

    tools/install.sh

The image exists only on machines where you ran this, so jobs that land elsewhere fail. Publish it to a registry and pin its digest before sharing.

GPU types (`gpu-speech-to-text`, `gpu-generate`, `gpu-video-720p`) are untested. On a Linux NVIDIA machine run `docker build -t mesh.local/gpu:v1 tools/gpu`, then offer it with `-runtime docker -gpu 1 -mem 16384 -disk 20480`. Your own jobs only.

## Sign-on with Keycloak (development setup)

    deploy/keycloak/setup.sh
    export MESH_OIDC_ISSUER=http://localhost:8180/realms/computemesh

Creates users alice and bob (consumers at company acme) and peter (provider). Passwords are in `~/.computemesh/keycloak.env`. Manage users at http://localhost:8180 as `admin`: give each the `consumer` or `provider` role, and put company members in a group under `companies`. Company members share jobs and machines.

With `MESH_SHARE=1`, VM and gVisor nodes can be shared (see the levels below); plain Docker nodes only take their owner's jobs. The dashboard address in `realm.py` is fixed to port 8081.

## Accounts

`MESH_API_KEY` is the operator key. The operator invites users; each sees only their own jobs and hardware. Nodes run only their owner's jobs. `MESH_SHARE=1` lets any node run any job: do not use it with other people until jobs run in VMs.

## Test

    go test ./...

Downloads a temporary PostgreSQL on first run. The end-to-end test uses a fake runtime, not Docker.

## Not done yet

- Kata Containers (needs Linux with KVM)
- mTLS: nodes use bearer tokens, so the API listens on localhost only
- S3: inputs and outputs are local files behind signed URLs
- Disk limit is matched at claim time but not enforced while a job runs
- One job per node; one agent per macOS or Linux login
- No agent installer, key reset or account removal
- Metering records wall-clock seconds only; no verification

## Billing (no real payments yet)

Each provider sets an hourly price per machine (Manage panel). With billing on, a machine without a price takes only its owner's jobs. Jobs are billed per second of running time, at least 1 minute, and hold the machine only while they run. The price a job pays is fixed at deploy: a chosen machine's price then, or for automatic placement the customer's highest price (by default the highest among machines it may use).

Set `MESH_BILLING=1` to turn it on. Accounts are prepaid: the operator adds credit on the Billing page after receiving money some other way. Prices and the platform's share are set in `cmd/api/main.go`.

- A deploy is refused unless the balance covers the job's whole time limit, plus other unfinished jobs.
- Charged: successful jobs, and jobs cancelled while running. Time is measured by the server, at least 1 minute.
- Free: failed or lost attempts, jobs on your own machine, and the operator's own jobs.
- Not built: card payments, payouts to providers, invoices, VAT, refunds.
- Results are not verified, so a dishonest provider could report success without doing the work.

## Roles

A person with their own account can choose consumer, provider or both under Settings. Roles of company members are set by the operator in Keycloak. A user with neither role in Keycloak stays blocked.

## Shared and private machines

A machine takes other accounts' jobs only if it isolates each job and `MESH_SHARE=1`.

| Level | Machine | Other companies' jobs |
|---|---|---|
| Confidential | KVM with SEV-SNP or TDX, Kata Confidential Containers | **Not built.** Shown as not available. |
| Isolated | Mac, or Linux with KVM: a VM per job | Yes (the default a job requires) |
| Standard | Linux without KVM, Docker with gVisor | Only jobs that choose "Standard or better" |
| none | plain Docker, Kubernetes | Never: owner's jobs only |

gVisor is weaker than a VM. At the Isolated and Standard levels the machine's owner can still read a job's data. The level is reported by the agent, so the server trusts the owner not to modify it.

### Linux provider with KVM (untested)

Needs `/dev/kvm` readable and writable by the user, [Lima](https://lima-vm.io) and QEMU. Run as a normal user, not root:

    go run ./cmd/agent -server URL -enroll TOKEN -runtime vm

For ready-made job types also run `tools/install.sh`. GPUs are not available inside the VM.

## Who runs whose jobs

A company's machines run its own jobs. To lend them to another company, that company requests capacity in the Marketplace and the owner accepts. It covers all of the owner's machines; the owner can end it at any time. Shared machines must run jobs in a VM or gVisor, and the owner can read what runs on them. The operator can block a machine (with a reason the owner sees) or remove it, but cannot change its price or who may use it.

The operator's own machines take everyone's jobs. Community machines (anyone, public data) are off; `MESH_COMMUNITY=1` turns them on.

## Marketplace

A company admin (Keycloak role `company-admin` plus membership of a company) can list the company, request another company's capacity, and accept or decline requests. The operator approves listings. Nothing is shared until the machine owner accepts. Accepting the terms is checked but not recorded.

## Adding a machine

Build the downloads once (`tools/build-agents.sh`), then use **Hardware → Add your hardware**: one command, no source code or Go. The agent measures the machine and offers half of its CPU and memory unless you set limits. Ready-made job types still need `tools/install.sh` on the provider machine. The installer runs the agent as a service (systemd on Linux, launchd on macOS) that starts again after a crash or reboot; on a Mac it runs while you are logged in. Add `-foreground` to run it in the terminal instead. The agent reconnects by itself after a network drop, and retries job input and results.

## Kubernetes provider

`agent -runtime k8s -context NAME` runs each job as a pod in the namespace `computemesh-jobs`: non-root, read-only, no service account token, network blocked by a NetworkPolicy. It offers half of the largest node. Pods share the node's kernel, so it takes only the owner's jobs; sharing would need a VM per pod (Kata), which is not built. Ready-made job types need their image in the cluster.

## Approving machines

A machine is ready as soon as it connects; there is no approval step. Any company member with the provider role can add one, and partners' jobs can then run on it. **Remove machine** disconnects it at once.

## Importing a Kubernetes cluster

**Hardware → Add your hardware → Kubernetes cluster** gives one `kubectl apply -f .../import/TOKEN.yaml`. It installs the agent in `computemesh-agent` with permission to manage pods in `computemesh-jobs`, keep its own identity and read node sizes. The pod downloads kubectl from dl.k8s.io and the agent from your server. Set `MESH_AGENT_URL` if pods reach the server at another address. To remove: **Remove machine**, then `kubectl delete ns computemesh-agent computemesh-jobs`.

The install command sets up what a VM needs, after asking (`-yes` skips the question): Lima 2.3.2 into `~/.computemesh/lima` with a pinned checksum, and on Linux QEMU and `kvm` group membership through `sudo`. The Linux steps have not been run on a real machine.

## CI/CD (GitHub Actions and GitLab CI)

Connect a private repository on the CI/CD page. The server checks it every 30 seconds for queued jobs labelled `computemesh` and runs each on a one-time GitHub runner, on your own machines only.

- The GitHub token (fine-grained: Administration read and write, Actions read) is stored encrypted with `~/.computemesh/secret.key`. Whoever runs the server can use it.
- Build jobs have network access and a writable filesystem, so they are never placed on another company's machine. They can reach the machine's local network, including cloud metadata.
- Not root: steps cannot use `sudo`, Docker or service containers.
- A VM machine downloads the runner image for every build.
- GitLab (gitlab.com or your own server): the token needs `read_api` and `create_runner`, and Maintainer on a private project. Jobs tagged `computemesh` run with the shell executor in GitLab's runner image, so `image:` is ignored. The runner token is long-lived; the machine running a build can read it.
- Not supported: Kubernetes machines, public repositories, organization or group runners.
- A self-hosted GitLab needs HTTPS with a publicly trusted certificate, and the ComputeMesh server and the build machine must both reach it. Addresses on private networks are refused unless the operator lists the host in `MESH_CI_ALLOW_HOSTS`.
- Not yet tried against a real GitHub or GitLab repository.

## Agent tasks

Tick **Network access** when deploying to run an agent, or anything else that calls an API. It runs only on your own machines, only a company admin can start it, and it is free. The job can reach whatever the machine can reach (on a cloud server, that includes its metadata service and any role attached to it). Environment variables are hidden in the app and erased when the job ends; until then they are stored unencrypted in the database, and the job can print them in its logs. A job can run for at most 24 hours. Always-on agents are not supported yet.

## Rented Kubernetes clusters

An owner switches on **Partners can rent a cluster** for a machine that runs work in a VM. A partner then rents one from the Marketplace for 1 to 24 hours and downloads its kubeconfig. It is k3s in a VM of its own, deleted on release or at the time limit, and billed per second at the machine's price, start-up included.

- The renter is admin of the `workspace` namespace only. Privileged pods, host networking and host folders are refused.
- The VM can reach the internet but not the host or private networks. No ports other than the Kubernetes API are forwarded.
- **The API is reachable from the hosting computer only** (127.0.0.1). Using it from elsewhere needs a relay on a public server, which is not built.
- A lost connection longer than the lease, or an agent restart, deletes the cluster and its data.

## Sharing a Kubernetes cluster or Docker host

Both can be shared with partners at the Standard level, when jobs run under gVisor. Without it they take only the owner's jobs.

- **Docker host:** run `install.sh SERVER -gvisor-only` on the host once, then the Docker command from Add your hardware.
- **Kubernetes:** the cluster needs a RuntimeClass named `gvisor` and a network plugin that enforces NetworkPolicy. The agent starts a test pod when the cluster is added and on every start, and shares only if the pod is under gVisor and cannot reach the cluster API or the internet.
- A cluster or host already added stays as it was: remove it and add it again.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
