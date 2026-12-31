---
aside: false
pageClass: wide-page
---

# Provider, consumer and operator

ComputeMesh is a marketplace for computing power between companies. Three parties take part, and the rest of this documentation uses these names.

![The operator runs ComputeMesh and connects consumers, who run jobs, with providers, who share hardware. Job files go directly between consumer and provider.](/arch-roles.svg)

| | Provider | Consumer | Operator |
|---|---|---|---|
| **Who** | A company that owns hardware | A company that needs computing power | The organisation that runs the ComputeMesh server |
| **Brings** | GPUs, processors, memory and disk | Jobs, data and credit | The platform that connects both sides |
| **Decides** | Price, conditions, and which consumers may use its machines | Which provider and machine to use, and which data to send | Which companies and offers are admitted, and [the billing rules](./pricing#billing-rules) |
| **Money** | Earns the agreed price, minus the platform fee | Pays for the time used | Keeps the platform fee |
| **Does not** | See a consumer's other jobs | Get access to the machine itself, only to its own job | Own the machines, or choose partners for anyone |

One company can be both provider and consumer. A consumer here is always a company, not a private person.

## How they work together

1. **The operator admits both companies** and approves the provider's offer.
2. **The provider shares a machine**, with a price and conditions.
3. **The consumer requests access** and accepts those conditions. The provider accepts or declines.
4. **The consumer runs jobs.** ComputeMesh chooses a machine that fits, checks the agreement and measures the time.
5. **Each side sees its own billing:** the consumer what it paid, the provider what it earned.

The agreement is between the provider and the consumer. The operator's software records it and enforces the limits it can check. It does not replace a contract between the companies.

## Who is responsible for what

| | Provider | Consumer | Operator |
|---|---|---|---|
| Hardware, power, network and system updates | ● | | |
| The ComputeMesh server, its updates and backups | | | ● |
| What a job contains, and which data it uses | | ● | |
| Treating a consumer's data confidentially | ● | | ● |
| Managing its own people and access keys | ● | ● | |

[Shared responsibility](./responsibilities) has the full list. The machine's owner can technically read a job's data, so choose providers you trust.

## Where to go next

| You are | Start with |
|---|---|
| A provider | [Share your hardware](./providers), then [supported platforms](./platforms) |
| A consumer | [Run a job](./run-jobs), or follow [a complete example](./example) |
| An operator | [Host your own server](./hosting), then [operate the platform](./operations) |

At computemesh.io, the operator is whoever runs that service. If you [host your own server](./hosting), your company is the operator.
