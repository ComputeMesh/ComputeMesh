# Use it inside your company

You can run ComputeMesh on your own server, only for your own people. Teams then share the GPUs and servers the company already owns, instead of each team buying its own. A closed group of companies that know each other can do the same.

ComputeMesh is an early preview. Start with a few machines and work that is not critical.

## Is it for you?

| Your situation | How to set it up |
|---|---|
| One company, everyone may use every machine | One company account. Jobs on its own machines are free |
| Departments with their own machines, access or costs | One company account for each department |
| Several companies that know each other | One account for each company, on a server that one of them runs |

A scheduler for one large cluster, such as Slurm or Kubernetes, may suit you better if all your machines stand in one place and one team runs them. ComputeMesh is for machines in different places, with different owners.

## Set it up

1. [Install the server](./hosting#install). Registration is closed from the start (`MESH_SIGNUP=0`), so only companies you add can get in.
2. Decide about prices. Without them, set `MESH_BILLING=0` in `.env` and nobody pays. With them, each department sees what it used and what it earned.
3. To keep files off the server, set `MESH_SIGNAL_ONLY=1`. See [Signal only](./hosting#signal-only) for what is then switched off.
4. Sign in as operator, open **Administration** and choose **Add company** for your company, or for each department.
5. Each admin invites colleagues under **Team** and [adds servers](./providers#add-servers) with one command.

## Departments

![Department A owns GPU servers and invited department B, which runs jobs there. Department C does not see the offer.](/departments.svg)

A department with an account of its own works like a company. Its files, jobs and keys are separate from the others.

1. The department that owns machines publishes its offer, and you approve it under **Administration**.
2. It [invites the departments](./provider-offer#invite-companies) that may use its machines. If the others should not see the offer, it chooses **Only companies I invite**.
3. An invited department accepts the conditions. Others can request access if they see the offer, and the owner decides.
4. From then on its jobs run on those machines. The owner can take a machine back at any time, with 2 minutes' notice.

## Where data goes

- Jobs run only on machines you connected, or on those of partners you accepted.
- The server holds names, sizes, times and settings. Whether it also holds files depends on the choice in step 3.
- An administrator of a machine can technically read the data of jobs on it. This is also true between departments.

The servers need outgoing HTTPS to your ComputeMesh server and to the places your jobs load images from. [Which ports are needed](./providers#which-ports-are-needed) has the full list.

## What to know first

- **No outside security review** has been done yet.
- **No monitoring or failover is included.** The server is one machine. While it is down, no new jobs start. Set up [backups](./hosting#backups).
- **A network without internet is not tested.** The standard setup gets its HTTPS certificates over the internet, and machines load job images from it.
- **One job on several machines** works only for machines in [one private network](./provider-machines#group-machines-in-one-private-network).
- **Sign-in** comes with its own user accounts. Connecting it to your company's directory is work you do in Keycloak, and we have not tested it.

ComputeMesh is open source under the Apache 2.0 license, so there is no license fee. You pay for your own servers and the time to look after them.
