# Book a machine

A job uses a partner's machine for minutes or hours, and the provider can take the machine back at any time. A **booking** keeps the machine for your company alone, from 1 day to 12 months, at a price for the whole time.

| | Single job | Booking |
|---|---|---|
| Price | The machine's hourly price | The provider's price for that length, or your own offer if it is accepted |
| You pay | Per started minute of use | The whole time, also when you do not use it |
| Who can use the machine | Any partner of the provider | Only your company |
| The provider needs it back | 2 minutes' notice | 7 days' notice |
| Good for | Work that can start again | Training, projects and servers that must stay |

## Book in one round

![Choose the days, pay the start price or offer your own, the provider answers, the machine is yours alone, and it is paid by week.](/booking.svg)

1. Open **Marketplace**, **Find capacity**, **Machines you can use**, and choose **Book**.
2. Choose the start and the number of days. Longer bookings can cost less per day, and you see the price of each length.
3. Choose how to pay:
   - **Pay the start price.** This is the price the provider shows.
   - **Name your price.** You offer less for the whole time, and get a yes or a no.

There are no counter-offers. What happens next depends on the provider:

| The provider | Start price | Your own price |
|---|---|---|
| Accepts automatically | Booked at once | Booked or refused at once |
| Answers personally | Waits for a yes or no | Waits for a yes or no. It is refused at once if it is below the provider's lowest price |
| Has set no prices | Not available | Waits for a yes or no |

::: warning An offer is binding
If your offer is accepted, the machine is booked, and that can be at once. While an offer waits for an answer, you can take it back.
:::

- After a no, you can still book at the start price. You can name your own price again after 24 hours. This counts for all machines of the same type from that provider.
- An offer that waits ends after 48 hours, or at its start if that is sooner. No answer means no booking, and costs nothing.
- Several companies can ask for the same days. The first agreement wins, and the others are told that the machine is taken. They never see each other's names or prices.
- An offer above the start price is booked at the start price.

People need to be company admins to book and to answer. Programs and [AI assistants](./integrations#ai-assistants) can do it too, with a Manager or Admin [access key](./roles#access-keys-for-programs). The same rules apply to them, and an offer they make binds your company just the same.

## Book several machines together

If a provider has several machines of the same type, you can book up to 50 of them at once. Choose **Book** on one of them, then **How many machines of this type**.

- You get **all of them or none**. The price you see or offer is for all of them together.
- Machines are the same type if processor, memory, graphics card, protection, location and price list are the same. Others than the one you chose must be online and free for all the days.
- A provider can give a discount from a number of machines on. You see it next to the price.
- After that, each machine stands alone. If one fails, you are paid back for that one, and the others stay booked. You can end all of them, or only one.
- When you deploy, choose one of the machines and keep **Run on whichever of my booked machines is free**. Together with a [folder of files](./run-jobs#run-a-whole-folder-on-many-machines), all of them work through the files. If one machine is lost, its job starts again on another. A job with a volume, SSH or a web app stays on the machine you chose.

If the provider has [checked a private network](./provider-machines#group-machines-in-one-private-network) between the machines, each of them shows its group, how many are connected and the measured speed, under **Marketplace** and when you deploy. A button such as **Book 4 together** picks all machines of the group that are the same type and free for the next 30 days. It books machines of this group only, or nothing. You can still change the number and the days. That suits [one big job on several machines](./teams), such as training a model.

The provider's machines measured the speed themselves, once, each to one other machine. It is not a promise, and an encrypted job [gets less](./teams). For a long booking, try one day first.

Jobs on different machines cannot reach each other, with one exception: [one job on several machines](./teams), which you start as a team.

## Use your booking

Choose the booked machine when you deploy. It shows **Booked** instead of a price.

- Run as many jobs as you like, one after another. They cost nothing more.
- A job may run until the booking ends, instead of 24 hours at most.
- Each job is still deleted from the machine when it ends. Keep files in a [volume](./storage#volumes-keep-files-between-runs) in your own storage.
- For more days, choose **Ask for more days**. That is a new offer, which the provider can accept or not.

## Pay for a booking

- You pay each week in advance. A booking of up to 7 days is paid at its start.
- The provider is paid when each week is over, minus the [platform fee](./pricing).
- Time when the machine is offline for more than 2 minutes is not paid for. You get it back when the week is settled.
- If your credit does not cover the next week, the booking ends there. You are warned 3 days before.

## End a booking early

| Who and when | What happens |
|---|---|
| Either side, more than 7 days before the start | Cancelled, free of charge |
| Consumer, booking of 7 days or more | Ends 7 days later. Unused days that were paid are paid back |
| Consumer, booking of less than 7 days | Paid in full |
| Consumer, after the machine was offline for 24 hours | Can leave at once. Unused days are paid back |
| Provider, booking of 7 days or more | Ends 7 days later. The consumer pays until then |
| Provider, at once | Always possible, for example in an emergency. Running jobs get 2 minutes, payment stops, and the provider's profile shows a broken booking |

A company's card in the marketplace shows how many bookings it kept and how many it broke.

## For providers

Open **Hardware**, **Manage**, and find **Bookings**. For each shared machine you choose:

- **Partners can book this machine:** on or off
- **Accept automatically:** offers from your lowest price up are booked at once, and lower ones are refused. If it is off, you answer each offer
- a **start price** per day, which partners see
- a **lowest price** per day, which only you see. Lower offers are refused without asking you

You can set both prices for 1, 3 and 7 days or more. An example with invented prices:

| Booking of | Start price per day | Lowest price per day |
|---|---|---|
| 1 day or more | €28 | €25 |
| 3 days or more | €24 | €21 |
| 7 days or more | €20 | €17 |

A booking of 5 days then costs €120, and an offer of €105 or more is accepted. A row you leave empty uses the row above it.

If you have several machines with the same processor, memory and graphics card, **Use these prices for all machines of this type** copies the list to all of them. A machine you add later does not get it by itself: save the list again with this choice.

If you want to sell several at once, set **Cheaper as a group**, for example 10% less for 4 or more machines. Your lowest price falls by the same share. To keep a machine out of groups, switch off **Partners can book this machine** for it.

::: warning Automatic bookings bind you too
With **Accept automatically**, your company is bound without a person looking at the offer. Set a lowest price you are happy with. A partner can book a whole connected group at once. To keep a machine for yourself, switch off **Partners can book this machine** for it.
:::

During a booking nobody else can use the machine, your own company included. Machines that run only at certain hours cannot be booked. Taking back or removing a booked machine breaks the booking, and ComputeMesh asks you first.

## What a booking is not

- Not a promise that a machine never fails. It belongs to another company. If it goes offline, you do not pay for that time.
- Not protection from the machine's owner, who can technically [read the data of jobs](./security) that run on it.
- Not a replacement for a contract. ComputeMesh records what both companies agreed and applies these rules. Anything else, such as liability or data processing, is between the companies.

Bookings need a server with [billing switched on](./pricing). computemesh.io has it.
