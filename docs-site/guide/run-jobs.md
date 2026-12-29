# Run a job

1. Sign in and choose **Deploy job**.
2. **Choose a task**: a ready-made type, or your own container image pinned by digest.
3. **Add a file** of up to 100 MB. It appears in the job as `/in/input`.
4. **Choose a size**: processors, memory, disk and a time limit of up to 24 hours.
5. **Choose where**: any machine that fits, or a particular one. You can set a highest hourly price.

Write the output to `/out/result` (up to 100 MB). Then download it from the job's page.

## Large files: connect your own storage

Use your own S3-compatible bucket for files up to 5 GB.

**Once:** on the **Storage** page, enter the bucket name, region, access key and secret key. ComputeMesh checks them straight away.

**Each job:** in **Deploy job**, pick a file from the list and deploy. The result is saved back to your bucket and can also be downloaded from the job's page.

- The bucket is yours: you keep the files and pay for the storage.
- Your secret key is stored encrypted. Machines never receive it, only short-lived links to the files of one job.
- Create a key that can only read, write and list this one bucket.
- The machine's owner can read the data of jobs that run on it.
- On virtual machine providers, input and result must fit the machine's 10 GB virtual disk.
- Splitting and result checks work with uploaded files only. The file list shows up to 1,000 files.

If you prefer not to give ComputeMesh a key, paste **signed links** that you make yourself instead, one to read and one to write.

## Bring your own model

Put the model file in your connected storage, then choose it under **Model file** when deploying. The job finds it at `/model/` and its full path in the `MODEL` variable.

- A machine downloads each version of a file once and keeps it, up to 30 GB of models.
- Cached models are separate for each account. The machine's owner can read them.
- One file, up to 5 GB. Virtual machine providers also need it to fit their 10 GB virtual disk, so use smaller models there.

## Model endpoints

To keep a model running and send it requests, choose **Custom container**, enter a model server image pinned by digest, and set the **port** it listens on. The image must contain `curl`.

Requests go to `/v1/endpoints/<job number>/...` with an access key that has the **Jobs** role:

```sh
curl -H "Authorization: Bearer $KEY" https://your-server/v1/endpoints/42/v1/chat/completions \
  -d '{"messages":[{"role":"user","content":"Hello"}]}'
```

- The endpoint runs until its time limit (24 hours at most) or until you cancel it, and is billed for that time.
- The model server has no network. ComputeMesh passes requests to it through the machine's agent.
- Requests up to 1 MB. An ordinary answer is up to 4 MB and arrives whole, within 2 minutes.
- Send `"stream": true` to receive the answer as the model writes it (server-sent events), for up to 10 minutes and 32 MB. Older agents answer all at once until they update.
- Suited to light use: on virtual machines, each request adds some delay.
- It does not move to another machine without restarting, and has no load balancing.

## Split a big job

For work done line by line (embeddings, classify, compare outputs, CSV cleaning or your own image), choose how many jobs to split the file into, up to 50. They run on any free machines, and **Download all parts** joins the results in order. A header line is repeated in each part. Duplicate removal in CSV cleaning works within each part only.

## Check a result

Tick **Check the result** to run the job again on a second machine and compare the two outputs.

- You pay for both runs, and need two available machines.
- A difference does not say which run was wrong.
- Use it for jobs that give the same answer every time. Language model output often does not.

## Interruptible jobs

A job is **guaranteed** unless you tick **Interruptible**. An interruptible job costs less where the machine's owner offers a lower price, but the owner can take the machine back.

- **Warning:** the job is sent `SIGTERM` when the notice starts. This works on container machines and Mac virtual machines, not on Firecracker or Kubernetes machines. A program that does not handle the signal carries on until the notice ends.
- **Restart:** it goes back in the queue and starts on another approved machine that fits, within your price limit, even if you had chosen one machine. It starts from the beginning.
- **Cost:** you pay nothing for the interrupted run.
- **No other machine:** it waits until one is free or the reclaimed one is given back.

If your job must not start over, save its progress in your own storage as it goes, or run it as guaranteed.

## Keep files between runs

Give a job a **Volume** name. Its files are at `/data`, saved to your connected storage when the job ends, and restored for the next job with the same name, on any machine.

- Saved when the job ends by itself, also with an error. A cancelled, cut-off or out-of-time job keeps the last saved copy.
- A reclaimed job keeps its changes only if it stops during the notice.
- Container and gVisor machines only, not virtual machines.
- One job uses a volume at a time. It can hold up to the job's disk limit, 5 GB at most.
- Links between files are not kept.
- The machine's owner can read it.

## Pods with SSH

Give a job your **SSH public key** and it becomes a pod: it runs until its time limit, and you work in it with the ordinary `ssh` command.

1. Choose **Custom container** with an image that has `sh`, and paste the line from `~/.ssh/id_ed25519.pub`. Leave the command empty.
2. When the pod is running, its page shows the command and the machine's host key:

```sh
ssh -p 22001 pod@203.0.113.10
```

3. The first time, `ssh` shows a fingerprint. Accept it only if it matches the one on the job's page.

- **Straight to the machine.** The session does not pass through ComputeMesh, and there is nothing extra to install.
- **Only where SSH is offered.** The machine's owner must give a [public address and port](./providers#offer-ssh). Other machines show **SSH not offered**.
- **Inside the sandbox only.** You never reach the machine itself. Without network access the pod has no internet, the root filesystem is read-only, and you can write to `/tmp`, `/out` and `/data`.
- Shells and commands only: no `scp` or `sftp`, and no port forwarding. Copy a file with `ssh -p 22001 pod@203.0.113.10 "cat /data/file" > file`.
- Container, gVisor and Mac virtual machines.
- The machine's owner can read what is in the pod.

## Good to know

- **A failed program is not tried again.** You pay for [the time it used](./pricing). If the machine was at fault, the job is tried again elsewhere, up to three times in all, and those runs are free.
- **Disk space is limited.** A job that writes more than it asked for, in `/out` and its volume, is stopped and marked failed.
- Jobs have **no network access** unless you turn it on for [agent tasks](./agents).
- A pending job says why it is waiting, for example that the chosen machine is offline.
- You can cancel, run again, or copy a job and change it.
- Jobs can also be described as a Kubernetes `Job` file, using a supported subset of fields.
- Ready-made task types must first be installed on the provider's machine.

## Notebooks

Choose **Notebook** when you deploy. When the job is running, choose **Open notebook** to use JupyterLab in your browser. It includes NumPy, pandas and Matplotlib.

- The notebook has no internet access.
- Files are deleted when the job ends. Download what you want to keep first.
- You are charged while it runs. Cancel the job when you have finished.

## Location and renewable power

In the deploy window you can require a **Location**: the job runs only on machines in that country. **Prefer renewable power** makes the job wait up to 2 minutes for a machine on renewable power, then run on any machine.

Country and power are stated by each machine's owner and are not verified. A green leaf marks a machine whose owner states renewable power. The energy and CO₂ shown on a job's page are estimates from its size and run time, not measurements. CO₂ is calculated at about 475 g per kWh, roughly the world's average electricity, for every machine.

## Latency

**Latency from** chooses where latency is measured from, in the deploy window and under **Marketplace**, Machines:

- **My browser**: the time from you to the server and on to the machine.
- **My storage**: from the machine to your connected storage.
- A place you add under **Places…**: a public host that answers on port 443. A company has at most 5, managed by its admins.

Machines measure how long a connection takes to open; nothing is sent. Figures are refreshed about every 5 minutes, and every minute while a machine runs a job. **Longest latency allowed** keeps a job off machines that are farther away or not yet measured. A running job's page charts the latency.

**Location** can be a country or **EU only**. Each machine shows where its country comes from: its cloud provider, its owner, or an operator's check. A location that is not verified is not proof that data stays there.
