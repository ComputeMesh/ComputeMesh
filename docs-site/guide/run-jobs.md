# Run a job

A job takes an input, runs a container and gives back a result.

1. Sign in and choose **Deploy job**.
2. **Say what you want to do**, for example read documents, turn speech into text, train a model or run your own code. You then see the tasks for it, and ComputeMesh fills in a size that is enough. For a container image of your own, [pinned by digest](#find-an-image-s-digest), choose **Run my own code**, **Custom container**.
3. **Choose the input**: a file from your [connected storage](./storage), or a link. A self-hosted server can also accept an upload of up to 100 MB.
4. **Choose a size**: processors, memory, disk and a time limit of up to 24 hours. On a machine you have [booked](./bookings), a job can run until the booking ends.
5. **Choose where**: any machine that fits, or a particular one. **Suits this job** marks the machine that fits, is free now and costs least; your own come first. You can set a highest hourly price, a [location and a longest latency](./placement).

The input appears in the job as `/in/input`. Write the output to `/out/result`. With connected storage, the result is saved to your bucket.

## Find an image's digest

A name such as `alpine:3.22` can mean another image tomorrow. The digest always means the same one, so ComputeMesh asks for it. With Docker on your computer:

```sh
docker buildx imagetools inspect alpine:3.22
```

Take the value on the line `Digest` and put it after the name and an `@`, without the tag: `alpine@sha256:4934…`, with all 64 characters. The image must be public, and must exist for the processor type of the machine.

## What to expect

![A job is pending, assigned, running, and then succeeded, failed or cancelled. If its machine is lost or taken back, it waits for another one.](/job-states.svg)

- **A failed program is not tried again.** You pay for [the time it used](./pricing). If the machine was at fault, the job is tried again elsewhere, up to three times in all, and those runs are free.
- **Disk space is limited.** A job that writes more than it asked for, in `/out` and its volume, is stopped and marked failed.
- Jobs have **no network access** unless you turn it on for [AI agents](./agents).
- A pending job says why it is waiting, for example that the chosen machine is offline.
- With your own image, a shell command replaces the image's entrypoint. A command given in YAML or through the API does so if it starts with `sh`; any other is passed to the entrypoint.
- You can cancel, run again, or copy a job and change it.
- Jobs can also be described as a Kubernetes `Job` file, using a supported subset of fields.
- Ready-made task types must first be installed on the provider's machine.

## On demand and Spot

On another company's machine, every job is a **Spot** job: the provider can take the machine back at any time, after a countdown of 2 minutes. Your own machines are not affected. That is why idle machines can be lent at all: their owners get them back when they need them. To keep a machine for longer, [book it](./bookings).

An [operator](./hosting#on-demand-jobs) can also switch on **On demand** jobs. You then choose when you deploy. This is off on computemesh.io.

| | On demand | Spot |
|---|---|---|
| Price | The machine's normal price | Often lower, as the provider sets it |
| The provider takes the machine back | The job runs to its end | It stops after 2 minutes |
| The provider removes the machine | It stops after 2 minutes | It stops after 2 minutes |
| The machine fails or loses its connection | No warning is possible | No warning is possible |
| Good for | Long work that cannot start again | Everything else |

![The program is warned at the start of the countdown, its volume is saved before the end, and the job starts again on another machine.](/take-back.svg)

**You see it coming.** When a provider takes back or removes a machine your job runs on, a 120 second countdown appears on every page, and you get a notification. The machine stays in your list until it is over.

**Warning the program.** At the start of the countdown, the job is sent `SIGTERM`. This works on container machines and Mac virtual machines, not on Firecracker or Kubernetes machines. A program that does not handle the signal carries on until the end.

**Afterwards.** You pay nothing for a run that was cut short. The same happens when a provider pauses or stops sharing with your company and does not let running jobs finish.

- After a countdown, the job goes to another approved machine that fits, within your price limit, even if you had chosen one machine. If there is none, it waits.
- After a failure, ComputeMesh notices within about a minute. The job is tried again, up to three times in all. An On demand job for which you chose one machine waits for that machine: clone it to choose another.

The program always starts again from its first command. To go on from where it was, give the job a [volume](./storage#volumes-keep-files-between-runs), write its progress to `/data`, and look there first when it starts. A machine that fails gives no warning, so a job that must not lose anything also saves to your own storage as it goes. On demand is not a promise that a machine stays available: it belongs to another company, and it can fail.

## Templates for AI frameworks

Under **Ask a language model** and **Train or fine-tune a model**, three templates fill in an image, a command and a size for you. You can change all of them.

| Template | You bring | You get |
|---|---|---|
| **PyTorch script** | A `.py` file | What the script prints |
| **Prompts with vLLM** | A model and a file with one request per line | One answer per line |
| **Fine-tune a model** | A model and training examples, one per line | A trained LoRA adapter as `.tar.gz` |

- Jobs have no network, so a model comes from your storage: pack its folder with `tar -cf my-model.tar -C my-model .`, up to 5 GB, and choose it under **Model file**.
- The images are large: 4 to 10 GB to download and 12 to 37 GB on the machine's disk. The first run on a machine downloads the image, and that counts towards the time limit.
- They were tested on two cards, an NVIDIA Tesla T4 and an A10G, under gVisor, with a model of 1.5 billion parameters. Start with a small file and a short time limit.

## Give a machine back

You can stop using a partner's machine at any time and **stay partners**:

| You have | Do this |
|---|---|
| A job | **Cancel job** |
| A pod | [**Finish**](./pods#finish-early), which saves its files first |
| A rented cluster | **Release cluster** |
| A booking | [End the booking](./bookings#end-a-booking-early) |

**End partnership** is only for leaving the company: you then have to ask for access again. If a provider changed its conditions, you do not need to leave either. A company admin chooses **Review new conditions** under **Partners** or on the provider's card in the marketplace. Until then the conditions you agreed to stay valid.

## Test a machine for free

Before you run or book anything on a partner's machine, you can test it. In **Machines you can use**, choose **Test for free**. The button is there if the provider allows it and the machine is free. If the conditions you agreed on do not allow a job there now, the test does not start and you see why.

- It costs nothing, also without credit. The operator takes no fee, and the provider is not paid.
- It is always the same program: it measures the processor and the disk, and lists the graphics cards a job sees. It runs for about 15 seconds, plus a download the first time.
- The results of the last 30 days are in one table, next to each machine's price. Open **Machines you tested** under **Marketplace**, **Find capacity**.
- Your company can test each machine once every 30 days. If a test does not finish, you can try again, up to 3 times a day.

| Column | Means |
|---|---|
| One CPU, All CPUs | How much data the machine hashes (SHA-256) in a second. All CPUs uses at most 100 |
| Disk | Writing 256 MB where a job keeps its files |
| Start and finish | What a job takes on top of its own work. A first test can include a download |

Compare machines with a graphics card only with each other: their test uses another program for the processor. It does not measure how fast the card is.

The program runs on the provider's machine, so the figures help you choose but prove nothing. To see how your own program does, run it as a normal job with a short time limit: you pay for [the minutes it runs](./pricing#how-billing-works).

## Wait for a machine

If nothing in the marketplace fits, open **Not what you need?** under **Marketplace**, **Find capacity**, and choose **Tell me when it's free**. Say what you need: graphics card, processors, memory and highest price. You get one message when such a machine is free, and then the wait is over.

- It can be a partner's machine, or one of another company in the marketplace. For that one you request access first.
- The machine is not kept for you. To keep one, [book it](./bookings).
- Up to 10 at a time. Each ends after 90 days.

## Run a whole folder on many machines

For many documents, recordings, images or prompt files. In **Deploy job**, choose a folder of your [connected storage](./storage) instead of a file. Each file becomes one job, and together they are a **job group**.

- Every machine that is free takes the next file, so faster machines do more of them. There is nothing to divide or plan.
- Files in subfolders count too. A group has up to 100 files, unless the operator allows more unfinished jobs.
- Results go to the folder you name, with the same file name and `.result` at the end. It must be outside the input folder.
- The page of any of its jobs shows how many files are done, and how much each machine did. **Try again** runs only the failed or cancelled files. **Cancel the rest** keeps what is done.
- You get one message when the group is finished, not one for each file.
- If a machine is lost, its file goes back in the queue.
- Once a group is running, other jobs go first when a machine becomes free, so it does not block them.

Each file is one container start and one job on the bill. On another company's machine each started minute is charged for each file, so join very small files first. All files get the size that the largest one needs.

The machines do not work together on one file. For that, run [one job on several machines](./teams).

## Split a big job

*Self-hosted servers only, not in signal-only mode.*

For work done line by line (embeddings, classify, compare outputs, CSV cleaning or your own image), choose how many jobs to split the file into, up to 50. They run on any free machines, and **Download all parts** joins the results in order. A header line is repeated in each part. Duplicate removal in CSV cleaning works within each part only.

## Check a result

*Self-hosted servers only, not in signal-only mode.*

Tick **Check the result** to run the job again on a second machine and compare the two outputs.

- You pay for both runs, and need two available machines.
- A difference does not say which run was wrong.
- Use it for jobs that give the same answer every time. Language model output often does not.
