# A complete example

A company needs the text from a large PDF and has no free server. It uses a partner's machine. The companies and prices here are invented.

**You need:** an account with credit, a role that runs jobs, and an S3-compatible bucket connected under [Storage](./storage). For the first two steps you must be a company admin.

## 1. Find a company

Open **Marketplace**. Each card shows a company's GPUs, processors, memory, location and price. You can filter by country, isolation, GPU and whether a machine is online.

![The marketplace with four example companies, their GPUs, memory and prices.](/example-market.png)

## 2. Request access

Choose **Request access**, read the terms and send the request.

![The terms to accept before a request is sent.](/example-request.png)

They find it under **Partners** and accept or decline. Where the server sends email, both sides are told. You ask each company only once.

## 3. Run the job

1. On the partner's card, choose **Run a job**. The cheapest free machine is already selected.
2. Choose **Extract text from PDF**, and pick the PDF from your bucket.
3. Choose a size and a time limit. The line at the bottom shows the most the job can cost.
4. Choose **Deploy job**.

![The deploy window with ready-made tasks.](/example-deploy.png)

The task must be installed on the provider's machine. If it is not, the job says so while it waits.

## 4. Get the result

The job's page shows its state, the machine and the cost. The text is saved to your bucket.

## What it costs

Each provider sets its own price. In this invented example, it is €0.60 per hour:

| Running time | Cost |
|---|---|
| 20 seconds | €0.01, because each started minute counts |
| 3 minutes | €0.03 |
| 3 minutes 10 seconds | €0.04 |
| 30 minutes | €0.30 |

With a time limit of one hour, €0.60 of your credit is held while the job runs. What is not used is released when it ends. If the machine fails, you pay nothing. See [Pricing and billing](./pricing) and [Job, pod or booking](./compare).

## The other side

The provider installed the agent with one command, set a price and accepted the request. The job ran in its own virtual machine or gVisor sandbox without network access, and its files were deleted when it ended. The provider earns the price minus the platform fee.

::: warning
The machine's owner can technically read a job's data. Send only what your partner may see.
:::
