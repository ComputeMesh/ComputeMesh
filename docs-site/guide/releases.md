# Release notes

ComputeMesh is updated continuously during the preview. Agents update themselves, except inside imported Kubernetes clusters.

## December 2026

**Changed**
- Click a company in the marketplace to [see all its machines that are online](./providers#add-servers), with hardware, price, latency and the last speed test, also before you ask for access.
- Each machine shows [how much of the last 30 days it was online](./providers#uptime-and-load). Providers also see graphs of their own machines' load, under **Manage**, **Uptime and load**.
- **Deploy job** warns that logs can contain sensitive data, before you choose to keep them.
- Pages and live updates use much less internet traffic, because the hosted setup now compresses them.
- Each machine in the marketplace has a [health line](./providers#the-machine-check): the last check, download and disk speed, and how often it stayed connected during jobs.
- Time is billed per started minute, before per second. Jobs deployed earlier keep the old rule. The operator can set [the billing rules](./pricing#billing-rules): the platform fee, the unit of time and the shortest time charged.
- **SSH keys** moved from **Settings** to the menu, next to jobs and storage. The keys are still yours alone.
- Each person can [choose which emails they get](./operations#choose-your-emails), one kind at a time.
- Providers can [invite a company that is not on ComputeMesh yet](./provider-offer#invite-companies), by email or with a link. **Invite a company** now opens on the **Partners** page.
- **Partners** has its own page in the menu. Providers can [pause a company or stop sharing](./provider-offer#pause-or-stop-sharing) there, and choose whether its running jobs finish or stop after 2 minutes.
- **Add servers** goes step by step, with **Next** and **Back**. The first step asks what the servers are, and takes a group name, a tag and [how much each may share](./providers#add-servers).
- **Add servers** now recommends sharing everything, asks for a start and an end time, and says [what consumers see](./providers#add-servers). At least 1 GB of memory stays for the server's own system.
- Consumers see which machines are connected in one private network, and can [book them together](./bookings#book-several-machines-together). The provider's name for the group stays private.
- **Hardware** says where a machine is shared: in the marketplace, or with your partners only. Open ports that need a look are shown as **to check**.
- The number of a new server is easier to find: large and on its own line, in **Hardware** and on the server's screen. Servers that wait for approval come first in the list.
- **Manage**, **Network** fills in the server's public address by itself when you [offer SSH and web apps](./provider-machines#offer-ssh).
- Clear difference between facts and names: CPUs, memory, disk and graphics card come from the agent. What a provider writes, before called **Server type**, is now shown as an outlined tag that is [marked as not checked](./providers#add-servers).
- Providers see their own company in the [marketplace](./provider-offer), first in the list and marked **That's you**, with its state: in review, or in the marketplace.
- Conditions that block a provider's own machines are shown under **Your offer**. A waiting job names every condition in its way, and a free test that could never start is refused with the reason.
- Providers see in one sentence [what their conditions mean](./provider-offer#set-conditions), choose **Every day** or certain days, and are asked before they save conditions that leave out days or machines.
- Consumers can accept a provider's new conditions with **Review new conditions**, without ending the partnership. The app says that [giving a machine back](./run-jobs#give-a-machine-back) keeps the partnership.
- A server can have [up to 5 tags](./providers#add-servers), shown in their own column, **Provider tags**.
- Clicking a notification marks it as read, for your whole company.
- Much faster with many servers: in a test with 250 servers and 100 open browsers, requests are usually answered in under a tenth of a second.
- **Deploy job** shows the later steps only after you say what you want to do.
- The form, the error message and the documentation now say [how to find an image's digest](./run-jobs#find-an-image-s-digest).
- Fixed: some buttons were shown to people who may not use them, such as **Revoke** for another person's access key. People without a role are told whom to ask.
- The documentation shows how to [add many servers with Ansible](./providers#add-many-servers-with-your-own-tools).
- Self-hosting: `restore.sh` [brings a backup back](./hosting#restore-a-backup) on a new server.
- Fixed: when one machine of a group was removed, the others no longer counted as connected.
- Partners no longer get the number of machines in a group, which also counted machines that were not shared.
- Fixed: the **+** button for the number of servers did nothing.
- Security: a new server gets no jobs until a company admin [approves it](./providers#add-servers) by comparing a number. The command for several servers works for 4 hours instead of 24, and can be cancelled. Servers added before stay approved.
- Your own price for a booking can be tried once in 24 hours for a type of machine, no longer for each machine.
- Bookings have one round: an offer is accepted or not, with no counter-offers. Providers set a start price and a lowest price for each length, for one machine or all of one type, and can accept automatically. Earlier **Book now** prices were kept as start prices.
- In the API, `POST /v1/bookings/{id}/offer` is gone, and `POST /v1/nodes/{id}/booking` takes `auto` and `prices` instead of `book_day` and `book_min`.
- Security fix: on some gVisor machines, files that a finished GPU job had locked were not deleted. They now are, and a machine takes no more jobs while any file of the last one is left.
- A new machine is online at once, while it still prepares the ready-made job images.
- A machine starts its next waiting job at once, instead of up to 10 seconds later.
- A home page and documentation that explain the marketplace, its three roles and who pays whom.
- A clearer web app: Overview shows what needs your attention first, Notifications has its own page, Storage opens folders, and Billing names each of your jobs.
- A job whose own program fails is now charged for the time it used, and runs only once. Runs that fail because of the machine stay free.
- New access keys end after 90 days unless you choose another period. Existing keys are unchanged.
- Removing a person also revokes keys that were made with their keys.
- Only a company admin can change a machine's sharing and location, and a Viewer key no longer shows a job's variables.
- The limit on unfinished jobs also counts jobs that are run again, and a job run again keeps its highest price.
- A job that writes more disk than it asked for is stopped.
- Jobs on other companies' machines are now all [Spot](./run-jobs#on-demand-and-spot) jobs with one price for each machine: the provider can take it back after 2 minutes. Operators can switch On demand jobs on.
- Taking a machine back now has a notice of 2 minutes instead of 10. Removing a machine has the same notice and can be undone during it. Providers and consumers see the countdown.
- A model file is deleted from the machine when its job ends. Choose to keep it if the next job should start faster.
- A [volume](./storage#volumes-keep-files-between-runs) is now also saved at the time limit, and before a provider takes the machine back.
- An agent that starts again after a crash first removes what the interrupted job left behind.
- Managing a machine is one panel: sharing and price, network and SSH, energy and location, take back or remove.
- With your own image, a command that starts with `sh` now replaces the image's entrypoint.

**Fixed**
- The template **Fine-tune a model** now also works on older NVIDIA cards, such as the Tesla T4.
- A ready-made task with a file from your storage could not be deployed where uploads are off: the button did nothing.

**New**
- [Prepare documents for Haystack](./guide-haystack): a zip of PDF, Word or text files in, passages with embeddings out. A component starts it from a Haystack pipeline.
- [Invite companies](./provider-offer#invite-companies): they accept your conditions and can start at once. You can show your offer [only to them](./provider-offer#choose-who-can-find-you), and the list stays private.
- What you can [train](./ai#training), and what was tested.
- A guide to [running Qwen](./guide-qwen), an open language model.
- [Use it inside your company](./internal-use): how to run ComputeMesh for your own departments. `MESH_BILLING=0` in `deploy/hosted` switches prices off.
- [One job on several machines](./teams): machines you booked in one private network work together as `node-1`, `node-2` and so on, over a closed and encrypted network of their own.
- [Group machines](./provider-machines#group-machines-in-one-private-network) that stand in one private network, and check that they reach each other and how fast. Partners see the result when they book several.
- [Book several machines together](./bookings#book-several-machines-together), all or none, at one price. Providers can give a discount for groups, and jobs run on whichever booked machine is free.
- [Run a whole folder](./run-jobs#run-a-whole-folder-on-many-machines) of your storage as one job group, on every machine that is free.
- **Deploy** starts with what you want to do, then fills in the size and marks the machine that suits the job.
- **Add servers** is one command: the machine finds out what it can do, and the panel follows it until it is shared.
- [Book a machine](./bookings) for days or months, at the provider's price or with one offer of your own. Also through the API and AI assistants
- [Company profiles](./provider-offer#your-company-profile) with a name of your choice. A change is published once the company and the operator both accept it
- Lists of usual values in forms, with **Other** for your own
- [Machine check](./providers#the-machine-check): each machine shows when it was last tested, and the results
- [Test a partner's machine for free](./run-jobs#test-a-machine-for-free) before you use or book it, where its provider allows it. Also for AI assistants
- [Planned maintenance](./provider-machines#plan-maintenance), announced to partners at least 24 hours before
- [Tell me when it's free](./run-jobs#wait-for-a-machine): one message when a machine you need is available
- [Low credit message](./pricing#what-happens-when-my-credit-reaches-zero), by email and chat
- [Data centre certificates](./provider-offer#show-a-data-centre-certificate) that the operator has looked up
- A public [status page](./operations#status-page) with past problems
- [Templates](./run-jobs#templates-for-ai-frameworks) for PyTorch, vLLM and fine-tuning
- Guides for [speech to text](./guide-speech), [your own script](./guide-script) and [long work](./guide-resume), and [job, pod or booking](./compare)
- The documentation as [plain text for AI assistants](./integrations#documentation-for-assistants)
- Connect [Google Cloud Storage and Azure Blob Storage](./storage#connect-your-storage), as well as S3
- [Test a storage connection](./storage#test-the-connection): list, write, read and delete
- [Run SQL on files](./data-tools), and how to work with Snowflake, Databricks, BigQuery and Airflow
- [Company logos](./provider-offer#show-your-logo) in the marketplace and on machines, once the operator has approved them
- [Download your company's data](./data-protection#download-your-data) as one file
- [A local server with one Docker command](./try-it#a-real-server-with-docker)
- [Pods with SSH](./pods), straight to the machine
- [Web apps in pods](./web-apps), opened from the browser, for operators to switch on
- A [check from the internet](./provider-machines#offer-ssh) that shows whether a machine can offer SSH
- [Choose which addresses can connect](./pods#who-can-connect) to a job. Providers can require it
- [Saved SSH keys](./pods#your-keys): add your public key once and choose it when you deploy
- [Finish a pod early](./pods#finish-early) and keep its files
- Providers see [which machines are in use](./provider-machines#see-what-is-running), by whom, and until when
- [Volumes](./storage#volumes-keep-files-between-runs) that keep files between runs
- [Signal-only mode](./hosting#signal-only)
- Agreements that ComputeMesh enforces, and partner approval of price increases
- Invitations by email link
- GPU jobs, tested on an NVIDIA Tesla T4
- For operators: encrypted backups, separate database logins and automatic deletion of old data
