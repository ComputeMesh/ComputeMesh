# Release notes

ComputeMesh is updated continuously during the preview. Agents update themselves, except inside imported Kubernetes clusters.

## December 2026

**Changed**
- A home page and documentation that explain the marketplace, its three roles and who pays whom.
- A clearer web app: Overview shows what needs your attention first, Notifications has its own page, Storage opens folders, and Billing names each of your jobs.
- The marketplace has three parts: find capacity, your offer, and partners.
- A job whose own program fails is now charged for the time it used, and runs only once. Runs that fail because of the machine stay free.
- New access keys end after 90 days unless you choose another period. Existing keys are unchanged.
- A job that writes more disk than it asked for is stopped.

**New**
- [Download your company's data](./data-protection#download-your-data) as one file
- [Gaia-X readiness](./gaia-x): what is prepared and what is missing
- [Pods with SSH](./pods), straight to the machine
- [Web apps in pods](./web-apps), opened from the browser, for operators to switch on
- [Interruptible jobs](./run-jobs#interruptible-jobs) at a lower price, and taking a machine back
- [Volumes](./storage#volumes-keep-files-between-runs) that keep files between runs
- [Signal-only mode](./hosting#signal-only)
- Agreements that ComputeMesh enforces, and partner approval of price increases
- Invitations by email link
- GPU jobs, tested on an NVIDIA Tesla T4
- For operators: encrypted backups, separate database logins and automatic deletion of old data
