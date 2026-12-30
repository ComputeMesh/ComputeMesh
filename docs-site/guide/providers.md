# Share your hardware

For companies that own GPUs, servers or other computers and want to earn from the time they stand idle. You set the price and the conditions, and nothing runs until you accept a company.

## Add a machine

Choose **Add hardware**, then run the command shown on the machine. It reports its own size and by default offers half. See [Supported platforms](./platforms) for what each kind of machine needs.

## You stay in control

- Accept or end partnerships at any time.
- Keep a machine for your company only.
- Set the hourly price for each machine. A new machine is for your company only, and you can share it once it has a price.
- When you add a machine again, its previous price is filled in for you to confirm.
- Limit processors, memory and hours of the day.
- Remove a machine; it disconnects immediately.

The agent reconnects by itself after a network problem and restarts after a reboot.

## What you earn

You receive the price of the time used, minus the platform fee. The app shows your share before you save a price. **Billing** lists what each job earned.

Earnings are recorded, but automatic payouts are not built yet. Agree with the operator how and when you are paid. See [Pricing and billing](./pricing).

## Changing a price

- A **lower** price applies to the next job.
- A **higher** price needs each partner's approval. They keep paying the old price until their admin accepts it.
- Partners are notified of every change, and when a job of theirs loses your machine.

## Take a machine back

Need your hardware? Choose **Reclaim…** in the machine's menu.

- **Interruptible** jobs of other companies get a 10 minute notice, then stop and go back in the queue.
- **Guaranteed** jobs run to their end.
- No new jobs from others start until you choose **Give back to sharing**. Your own company's jobs still run.

You are not paid for a run that was interrupted. In **Manage**, you can set a lower price for interruptible jobs.

## Offer SSH

Consumers can open a shell in their own [pods](./pods) on your machine, and the [web apps](./web-apps) in them where the operator has switched those on. It is off until you say how to reach it.

1. Open the machine's **Share** dialog and open **Optional: SSH, web apps and Kubernetes clusters**.
2. Enter the machine's **public IP address or host name**, and a **port** from 1024 to 65535.
3. Allow that port in your firewall. Behind a router, also forward it to the machine.
4. To let partners use it, tick the box, then save.

- The port is open only while a pod runs, and accepts only that pod's key, or people allowed to open its web app. Both use the same port.
- People who connect see the address you entered.
- Without a public address, leave the field empty. The machine still runs other jobs.

## Location and renewable power

In **Hardware**, open a machine's menu and choose **Location and power** to state its country and whether it runs on renewable power. Consumers can choose machines by these. A machine on renewable power shows a green leaf. ComputeMesh does not check the statement, so tick it only if you can show it. Each machine also measures and shows its round trip to the ComputeMesh server.

Consumers who can use your machine may have it time a connection to their public hosts, on port 443. It refuses private addresses. You can switch this off under **Location and power**.

On cloud servers the agent can read its region from the provider and sets the country itself; you cannot change it. Elsewhere you state it. The operator can check a location and mark it **Verified**.

## Ready-made job images

Leave **Install the ready-made AI job types** ticked when adding hardware. The machine builds the images, with their models inside, so jobs start without downloading them. You can also download your consumers' images ahead of time with the agent option `-preload`, followed by image names pinned by digest.

## Reliability

Consumers see how often a machine stayed connected through the jobs it took, once it has taken five.

## What the operator can do with your machines

The operator can **block** a machine that misbehaves. It takes no jobs until unblocked, running jobs go back to the queue, and you see the reason on the **Hardware** page. The operator can also **remove** a machine for good.

The operator cannot change your price, make your machine private or shared, or give another company access. Only you do that.

## Your responsibility

Your company can technically read the data of jobs that run on your machines, and must handle it responsibly.
