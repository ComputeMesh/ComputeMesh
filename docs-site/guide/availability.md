# Feature availability

There are two ways to use ComputeMesh:

- **computemesh.io:** the hosted preview. You sign in, and there is no server to install. Job files never pass through it ([signal-only mode](./hosting#signal-only)), so features that need the server to carry data are off.
- **Your own server** (self-hosted): your company [installs ComputeMesh](./hosting) on a server it runs, and can switch those features on.

Both work with your own machines and with partners' machines. You do not need your own server to share a machine or run a job.

| Feature | computemesh.io | Your own server |
|---|:---:|:---:|
| Jobs with your own container or a ready-made task | Yes | Yes |
| GPU jobs | Yes | Yes |
| Input and result in your own storage | Yes | Yes |
| File upload and download through the server | No | Yes |
| [Volumes](./storage#volumes-keep-files-between-runs) | Yes | Yes |
| [Pods with SSH](./pods) | Yes | Yes |
| [Web apps in pods](./web-apps) | Not yet | Yes, once set up |
| [AI agents](./agents) on your own machines | Yes | Yes |
| [Spot jobs](./run-jobs#on-demand-and-spot) | Yes | Yes |
| [On demand jobs](./run-jobs#on-demand-and-spot) | No | Yes, off by default |
| [Bookings](./bookings), with automatic acceptance | Yes | Yes, with billing on |
| [Machine check](./providers#the-machine-check) and [planned maintenance](./provider-machines#plan-maintenance) | Yes | Yes |
| [Free test of a machine](./run-jobs#test-a-machine-for-free), where its provider allows it | Yes | Yes |
| [Tell me when it's free](./run-jobs#wait-for-a-machine) | Yes | Yes |
| [Templates for AI frameworks](./run-jobs#templates-for-ai-frameworks) | Yes | Yes |
| [CI/CD builds](./integrations#ci-cd) on your own machines | Yes | Yes |
| [AI assistants](./integrations#ai-assistants) | Jobs on files in your storage | Yes |
| [Notebooks](./notebooks) | No | Yes |
| [Model endpoints](./notebooks#model-endpoints) | No | Yes |
| [Rented Kubernetes clusters](./clusters) | No | Yes |
| [Running a whole folder on many machines](./run-jobs#run-a-whole-folder-on-many-machines) | Yes | Yes |
| [Splitting](./run-jobs#split-a-big-job) and [checking](./run-jobs#check-a-result) a job | No | Yes |
| Partnerships, agreements and billing | Yes | Yes |
| [Inviting companies](./provider-offer#invite-companies), and showing an offer only to them | Yes | Yes |

GPU jobs, SSH and volumes also depend on what a machine's owner offers. See [Supported platforms](./platforms) and [Product status](./status).
