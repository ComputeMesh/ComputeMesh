# Feature availability

computemesh.io runs in [signal-only mode](./hosting#signal-only): job data stays off the server. Features that need the server to carry data are therefore off there. A self-hosted server can switch them on.

| Feature | computemesh.io | Self-hosted |
|---|:---:|:---:|
| Jobs with your own container or a ready-made task | Yes | Yes |
| GPU jobs | Yes | Yes |
| Input and result in your own storage | Yes | Yes |
| File upload and download through the server | No | Yes |
| [Volumes](./storage#volumes-keep-files-between-runs) | Yes | Yes |
| [Pods with SSH](./pods) | Yes | Yes |
| [Web apps in pods](./web-apps) | Not yet | Yes, once set up |
| [AI agents](./agents) on your own machines | Yes | Yes |
| [Interruptible jobs](./run-jobs#interruptible-jobs) | Yes | Yes |
| [CI/CD builds](./integrations#ci-cd) on your own machines | Yes | Yes |
| [AI assistants](./integrations#ai-assistants) | Jobs on files in your storage | Yes |
| [Notebooks](./notebooks) | No | Yes |
| [Model endpoints](./notebooks#model-endpoints) | No | Yes |
| [Rented Kubernetes clusters](./clusters) | No | Yes |
| [Splitting](./run-jobs#split-a-big-job) and [checking](./run-jobs#check-a-result) a job | No | Yes |
| Partnerships, agreements and billing | Yes | Yes |

GPU jobs, SSH and volumes also depend on what a machine's owner offers. See [Supported platforms](./platforms) and [Product status](./status).
