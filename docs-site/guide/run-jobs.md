# Run a job

A job takes an input, runs a container and gives back a result.

1. Sign in and choose **Deploy job**.
2. **Choose a task**: a ready-made type, or your own container image pinned by digest.
3. **Choose the input**: a file from your [connected storage](./storage), or a link. A self-hosted server can also accept an upload of up to 100 MB.
4. **Choose a size**: processors, memory, disk and a time limit of up to 24 hours.
5. **Choose where**: any machine that fits, or a particular one. You can set a highest hourly price, a [location and a longest latency](./placement).

The input appears in the job as `/in/input`. Write the output to `/out/result`. With connected storage, the result is saved to your bucket.

## What to expect

- **A failed program is not tried again.** You pay for [the time it used](./pricing). If the machine was at fault, the job is tried again elsewhere, up to three times in all, and those runs are free.
- **Disk space is limited.** A job that writes more than it asked for, in `/out` and its volume, is stopped and marked failed.
- Jobs have **no network access** unless you turn it on for [AI agents](./agents).
- A pending job says why it is waiting, for example that the chosen machine is offline.
- You can cancel, run again, or copy a job and change it.
- Jobs can also be described as a Kubernetes `Job` file, using a supported subset of fields.
- Ready-made task types must first be installed on the provider's machine.

## Interruptible jobs

A job is **guaranteed** unless you tick **Interruptible**. An interruptible job costs less where the machine's owner offers a lower price, but the owner can take the machine back.

- **Warning:** the job is sent `SIGTERM` when the notice starts. This works on container machines and Mac virtual machines, not on Firecracker or Kubernetes machines. A program that does not handle the signal carries on until the notice ends.
- **Restart:** it goes back in the queue and starts on another approved machine that fits, within your price limit, even if you had chosen one machine. It starts from the beginning.
- **Cost:** you pay nothing for the interrupted run.
- **No other machine:** it waits until one is free or the reclaimed one is given back.

If your job must not start over, save its progress in your own storage as it goes, or run it as guaranteed.

## Split a big job

*Self-hosted servers only, not in signal-only mode.*

For work done line by line (embeddings, classify, compare outputs, CSV cleaning or your own image), choose how many jobs to split the file into, up to 50. They run on any free machines, and **Download all parts** joins the results in order. A header line is repeated in each part. Duplicate removal in CSV cleaning works within each part only.

## Check a result

*Self-hosted servers only, not in signal-only mode.*

Tick **Check the result** to run the job again on a second machine and compare the two outputs.

- You pay for both runs, and need two available machines.
- A difference does not say which run was wrong.
- Use it for jobs that give the same answer every time. Language model output often does not.
