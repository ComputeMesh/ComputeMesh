---
aside: false
pageClass: wide-page
---

# Security questions

Short answers for a security or purchasing review. They describe the software. Where an answer depends on who runs the server, ask that operator.

## Status

| Question | Answer |
|---|---|
| Is it ready for production? | No. It is an [early preview](./status), not meant for sensitive or regulated data |
| Has it had an outside security review? | No |
| Is it certified, for example to ISO 27001 or SOC 2? | No |
| Is it Gaia-X compliant? | Not today. It is being prepared: see [Gaia-X readiness](./gaia-x) |
| Can we read the source code? | Yes, it is open source under Apache 2.0 |
| Can we run it ourselves? | Yes. See [Host your own server](./hosting) |

## Data

| Question | Answer |
|---|---|
| Do our job files pass through ComputeMesh? | Not in signal-only mode, which computemesh.io uses: they move between your storage and the machine. In default mode they do |
| Can the machine's owner read our data? | Yes, technically. Use partners you trust. [Confidential jobs](./confidential) are not available yet |
| Can the operator read our data? | The app does not show the operator your jobs. Whoever controls the server can technically reach what it stores |
| Can we keep work in one country or the EU? | You can require it. A location that is not marked as verified is not proof. See [Location](./placement) |
| How long is data kept? | Job files on the machine are deleted when the job ends. The operator sets the period for job details and logs. See [Data protection](./data-protection) |
| Can we take our data with us? | Yes. A company admin can [download it](./data-protection#download-your-data) as one JSON file |
| Can all our data be deleted? | Not automatically yet. Ask the operator |
| Is there a data processing agreement? | The software does not provide one. Ask the operator, and agree one with your partner where the law requires it |

## Encryption

| Question | Answer |
|---|---|
| In transit | HTTPS between browsers, machines and a hosted server |
| At rest | Job variables, logs, storage keys, tokens and webhook addresses are encrypted with AES-256-GCM. Names, email addresses, job names and commands are not. See [What is encrypted](./security#what-is-encrypted) |
| Who holds the key? | The server. This protects a copy of the database, not against someone who controls the server |
| Backups | With the supplied nightly script, they are encrypted before they leave the server, which cannot open them itself |

## Access

| Question | Answer |
|---|---|
| Single sign-on | People sign in through OpenID Connect with Keycloak. Connecting your own identity provider is not a tested feature |
| Two-factor sign-in | Required for the operator on servers set up with `deploy/hosted` |
| Roles | Company admin and members, who may run jobs, share hardware or both. Access keys have four levels. See [Roles and access](./roles) |
| What happens when someone leaves? | An admin removes them. They are refused at once and their access keys are revoked |
| Is there an activity log? | Yes. A company sees its own |

## Machines and jobs

| Question | Answer |
|---|---|
| How are jobs separated? | A virtual machine for each job, or a gVisor sandbox if the consumer allows it. See [Isolation levels](./security#isolation-levels) |
| Can a job reach our network? | Partners' jobs cannot, and by default no job has a network |
| Must we open a port? | No, unless you offer SSH and web apps. The agent connects outwards |
| Are agent updates protected? | They are signed, and the agent checks the signature |

## Problems

| Question | Answer |
|---|---|
| How do we report a weakness? | Privately, as described in the [security policy](https://github.com/ComputeMesh/ComputeMesh/blob/main/SECURITY.md) |
| Is there a guaranteed availability? | No, not during the preview |
| What if a machine fails? | The job is tried again on another machine, up to three times in all, and the failed runs are free |
