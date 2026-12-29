---
aside: false
pageClass: wide-page
---

# Pods with SSH

Give a job your **SSH public key** and it becomes a pod: it runs until its time limit, and you work in it with the ordinary `ssh` command.

![You connect straight to the pod on the provider's machine. ComputeMesh only passes on the address and the machine's host key.](/arch-ssh.svg)

## Start a pod

1. Choose **Custom container** with an image that has `sh`, and paste the line from `~/.ssh/id_ed25519.pub`. Leave the command empty.
2. When the pod is running, its page shows the command and the machine's host key:

```sh
ssh -p 22001 pod@203.0.113.10
```

3. The first time, `ssh` shows a fingerprint. Accept it only if it matches the one on the job's page.

## Good to know

- **Straight to the machine.** The session does not pass through ComputeMesh, and there is nothing extra to install.
- **Only where SSH is offered.** The machine's owner must give a [public address and port](./providers#offer-ssh). Other machines show **SSH not offered**.
- **Inside the sandbox only.** You never reach the machine itself. Without network access the pod has no internet, the root filesystem is read-only, and you can write to `/tmp`, `/out` and `/data`.
- Shells and commands only: no `scp` or `sftp`, and no port forwarding. To open a web app, use its [Open app](./web-apps) button. Copy a file with `ssh -p 22001 pod@203.0.113.10 "cat /data/file" > file`.
- Container, gVisor and Mac virtual machines.
- The machine's owner can read what is in the pod.
