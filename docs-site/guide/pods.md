---
aside: false
pageClass: wide-page
---

# Pods with SSH

Give a job your **SSH public key** and it becomes a pod: it runs until its time limit, and you work in it with the ordinary `ssh` command.

![You connect straight to the pod on the provider's machine. ComputeMesh only passes on the address and the machine's host key.](/arch-ssh.svg)

## Start a pod

1. **Once:** save your public key under **SSH keys** in the menu, below **Compute**. It is the line in `~/.ssh/id_ed25519.pub`. If you have none, make one with `ssh-keygen -t ed25519`. You can also add it while deploying your first pod.
2. Choose **Run my own code**, **Custom container** with an image that has `sh`, and pick your key under **SSH**. Leave the command empty.
3. When the pod is running, its page shows the command and the machine's host key:

```sh
ssh -p 22001 pod@203.0.113.10
```

4. The first time, `ssh` shows a fingerprint. Accept it only if it matches the one on the job's page.

## Your keys

- A key opens only the jobs you chose it for, and only while they run. It is never added to the provider's machine.
- Only you see and use your saved keys, up to 10. Your company gets a notification when one is added. When a person is removed from the company, their keys are deleted.
- After you delete a key, it cannot be chosen for new jobs. A job that already has it keeps it until it ends.
- Never paste your private key, the file without `.pub`. ComputeMesh refuses it.

## Finish early

Choose **Finish** on the job's page when you are done. The files in `/data` are saved to your [volume](./storage#volumes-keep-files-between-runs), the machine is free again, and you pay for the time used. Later, start a new pod with the same volume name to go on. **Cancel job** stops it without saving.

## Who can connect

List the addresses that may connect under **Who can connect** when you deploy, such as `203.0.113.7` or `198.51.100.0/24`. **Only my address** fills in the one you are using now. Some machines require a list.

- The machine closes connections from every other address before they can sign in. This covers SSH and [web apps](./web-apps).
- You can change the list on the job's page while the job runs. It takes effect within seconds, and ends connections that are no longer allowed.
- If your own address was turned away, for example after changing networks, the job's page shows it with an **Allow** button.
- Up to 20 entries, no wider than `/16` for IPv4 and `/32` for IPv6. An empty list allows any address: your key is still needed.
- An address is not a person. Everyone in one office often shares the same one, so the list adds to the SSH key and does not replace it.

## Good to know

- **Straight to the machine.** The session does not pass through ComputeMesh, and there is nothing extra to install.
- **Only where SSH is offered.** The machine's owner must give a [public address and port](./provider-machines#offer-ssh). Other machines show **SSH not offered**.
- **Inside the sandbox only.** You never reach the machine itself. Without network access the pod has no internet, the root filesystem is read-only, and you can write to `/tmp`, `/out` and `/data`.
- Shells and commands only: no `scp` or `sftp`, and no port forwarding. To open a web app, use its [Open app](./web-apps) button. Copy a file with `ssh -p 22001 pod@203.0.113.10 "cat /data/file" > file`.
- Container, gVisor and Mac virtual machines.
- The machine's owner can read what is in the pod.
