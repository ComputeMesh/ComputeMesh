# Shared responsibility

Security is shared between the [operator, the provider and the consumer](./participants). This table shows who takes care of what.

![From the data down to the server: the consumer looks after data and storage, the provider after the machine, the operator after the server. Isolation is shared.](/layers.svg)

| Area | Operator | Provider | Consumer |
|---|:---:|:---:|:---:|
| The server, its updates and backups | ● | | |
| Sign-in service and company approval | ● | | |
| Who is in a company, and their roles | | ● | ● |
| Choosing and accepting partners | | ● | ● |
| Physical security and updates of the machine | | ● | |
| Firewall, and whether SSH is offered | | ● | |
| Isolation of jobs: supplied by the software, on a supported platform | ● | ● | |
| Handling job data on the machine responsibly | | ● | |
| What a job contains, and its container image | | | ● |
| Which data may leave the company | | | ● |
| Storage, its keys and copies of results | | | ● |
| Access keys and SSH keys | | ● | ● |

## If you run jobs

- Send only data that the machine's owner is allowed to see.
- Pin images by digest, and use images you trust.
- Limit the storage key to one bucket, and give access keys the smallest role.
- Keep your own copy of important results.

## If you share machines

- Keep the operating system, Docker and gVisor up to date.
- Do not share a computer that holds sensitive data of your own.
- Open an SSH port only if you want to offer it.
- Treat job data as your partner's confidential information.

## If you operate a server

- Follow [Host your own server](./hosting), and set up encrypted backups.
- Keep the key that signs agent updates away from the server.
- Publish terms of service and a privacy policy.
