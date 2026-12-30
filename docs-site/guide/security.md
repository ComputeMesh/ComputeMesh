# Security

This page explains what protects your work, and what does not. See also [Data protection](./data-protection) and [Shared responsibility](./responsibilities).

## Isolation levels

| Level | How work is separated | Availability |
|---|---|---|
| Isolated | Its own virtual machine, deleted afterwards | Default |
| Standard | gVisor sandbox | Used only if the consumer allows it for that job |
| Confidential | Encrypted memory, hidden from the machine's owner | **Not available** |

On Linux, the agent reports whether AMD SEV-SNP or Intel TDX is switched on, and the machine gets a label such as **AMD SEV-SNP hardware**, with nothing for the owner to tick. It describes the hardware only: it is not independently checked, ordinary jobs do not use it, and the owner can still read their data. [Confidential jobs](./confidential) are in development.

## Controls on a job

- No network access (except AI agents and CI builds on your own machines, and rented clusters, which reach the internet only)
- Read-only system, unprivileged user, no extra Linux permissions
- Limits on processors, memory, processes, time and disk space
- Images pinned by digest
- A clean environment for each job

## What is left after a job

Nothing of a job is meant to stay on the machine for the next customer:

- The container or virtual machine is removed, with its memory and temporary files.
- The input, the result and everything else the job wrote is deleted, also files that the job has locked.
- A model file is deleted too, unless you chose to keep it. A kept model is never given to another company.
- **If anything cannot be deleted, the machine takes no more jobs** until it is.

The test `leftovers` in `test/gpu` checks this on a real machine: one customer fills files, memory and the graphics card's memory with a mark, and a second customer and the machine's owner search for it.

Deleting does not overwrite the disk. Someone who owns the machine and reads the bare disk could find old data, so providers should use an encrypted disk.

## What to understand before sending data

- **The provider can read your data.** Isolation protects the provider's computer from your job, and jobs from each other. It does not hide your data from the machine's owner.
- No sandbox or virtual machine is free of flaws. Work with companies you trust.
- Results are checked only if the consumer asks: a second run on another machine, compared byte for byte.
- Do not send highly sensitive or regulated data to another company's machine.

## SSH

![SSH goes straight to the pod. The agent accepts only the job's key.](/arch-ssh.svg)

SSH is off unless a machine's owner offers it. It then opens one port on that machine.

- It accepts only the public key given with the job. There are no passwords.
- It reaches the job's sandbox, never the machine itself.
- The consumer can [list the addresses](./pods#who-can-connect) that may connect, and a provider can require it. The agent closes all other connections before they can sign in.
- The number of connections and of failed attempts is limited.

## Web apps

[Web apps](./web-apps) use the same port as SSH, and the browser connects straight to the machine.

- The agent asks ComputeMesh about each visitor, and passes them to that one app only.
- Each app has its own host name, so one app's pages cannot read another's or ComputeMesh's.
- The machine makes its certificate's private key, and the key never leaves it.

## What is encrypted

- Connections use TLS.
- Job environment variables, signed storage links, job logs, storage secret keys, CI tokens, webhook addresses and cluster access files are stored encrypted (AES-256-GCM). Keys and tokens that only need checking are stored as hashes.
- Environment variables are erased when a job ends, so rerunning it means entering them again.
- Names, email addresses, company profiles, job names and commands are not encrypted by the application. Do not put secrets in a command.
- The key is kept on the server. This protects a copy of the database, not against someone who controls the server.

## Accounts

Sign-in uses single sign-on (OpenID Connect). Each company sees only its own jobs and billing.

- Access keys end after 90 days unless you choose another period, and can be revoked at any time.
- Servers set up with [`deploy/hosted`](./hosting) ask the operator for a second factor at sign-in.
- The operator's fixed key can be limited to named addresses.
