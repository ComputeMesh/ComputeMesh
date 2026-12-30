# Book a machine

A job uses a partner's machine for minutes or hours, and the provider can take the machine back at any time. A **booking** keeps the machine for your company alone, from 1 day to 12 months, at a price both companies agree on.

| | Single job | Booking |
|---|---|---|
| Price | The machine's hourly price | Agreed between the two companies, for the whole time |
| You pay | Per second of use | The whole time, also when you do not use it |
| Who can use the machine | Any partner of the provider | Only your company |
| The provider needs it back | 2 minutes' notice | 7 days' notice |
| Good for | Work that can start again | Training, projects and servers that must stay |

## Ask for a machine

1. Open **Marketplace**, **Find capacity**, **Machines you can use**, and choose **Book**.
2. Choose the start and the number of days, and offer a price for the whole time. You see what the same time costs at the normal hourly price, and what is due first.
3. Send the offer. The provider accepts it, declines it or suggests another price. You get an email.

If the provider has set a **Book now** price, paying it books the machine at once.

::: warning An offer is binding
If the other side accepts your offer, the machine is booked. You can take an offer back until then.
:::

## Agree on a price

- Either side can accept, decline, or suggest another price, start or length.
- One side answers at a time. Only the latest offer counts, and each side can make up to 5.
- An offer ends after 48 hours, or at its start if that is sooner. No answer means no booking, and costs nothing.
- Several companies can ask for the same days. The first agreement wins, and the others are told that the machine is taken. They never see each other's names or prices.
- All offers stay visible to both companies, with who made them on your side.

People need to be company admins to negotiate. Programs and [AI assistants](./integrations#ai-assistants) can do it too, with a Manager or Admin [access key](./roles#access-keys-for-programs). The same rules apply to them, and an offer they make binds your company just the same.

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

- whether partners can ask to book it
- a **Book now** price per day, if you want bookings without being asked
- a **lowest price** per day, which only you see. Lower offers are declined automatically

During a booking nobody else can use the machine, your own company included. Machines that run only at certain hours cannot be booked. Taking back or removing a booked machine breaks the booking, and ComputeMesh asks you first.

## What a booking is not

- Not a promise that a machine never fails. It belongs to another company. If it goes offline, you do not pay for that time.
- Not protection from the machine's owner, who can technically [read the data of jobs](./security) that run on it.
- Not a replacement for a contract. ComputeMesh records what both companies agreed and applies these rules. Anything else, such as liability or data processing, is between the companies.

Bookings need a server with [billing switched on](./pricing). computemesh.io has it.
