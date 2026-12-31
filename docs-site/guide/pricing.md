# Pricing and billing

ComputeMesh has no price list of its own. **Each provider sets an hourly price for each machine**, and the consumer sees it before running anything. Running a job there accepts that price. To have a machine for days or months, you [book it](./bookings) at a price for the whole time.

## Who pays whom

![The consumer pays the price for the time used. The operator keeps the platform fee and the provider earns the rest.](/money.svg)

| | Consumer | Provider | Operator |
|---|---|---|---|
| **Pays** | The time its jobs use on partners' machines, and its bookings | The platform fee, taken from each paid job | The cost of running the platform |
| **Receives** | Computing power | The price minus the platform fee | The platform fee |
| **Free of charge** | Jobs on its own machines, and runs that fail because of the machine | Jobs on its own machines | |

The fee is a share of each charge that the operator sets. The app shows providers what they receive before they save a price. [A complete example](./example#what-it-costs) shows what a job costs.

## How billing works

- Billed per started minute of running time: 1 minute and 1 second count as 2 minutes. The operator [can choose another rule](#billing-rules).
- The price is fixed when you deploy.
- The most a job could cost is held from your credit until it ends.
- A job whose own program fails, or runs out of time, memory or disk space, is charged for the time it used. It runs once and is not tried again.
- If the machine is at fault, or its owner takes it back, the run is free. Work on your own machines is always free.
- A rented cluster is billed until released, including the time it takes to start.

## Billing rules

The operator sets these on the **Billing** page. Everyone sees the present rules there, under **How billing works**.

| Rule | Choices | At the start |
|---|---|---|
| **Platform fee** | 0 to 50% of each charge | 15% |
| **Time is billed per** | Second, started minute or started hour | Started minute |
| **Shortest time charged** | None, or 1 minute to 1 hour | 1 minute |

A change holds for new jobs and bookings, and every company gets a notification. Jobs and bookings agreed before keep the rules they had. Providers always set their own prices. All amounts are in euros.

## How bookings are billed

A [booking](./bookings#pay-for-a-booking) is paid each week in advance, also for days without a job, and its jobs cost nothing more. The provider is paid after each week, for the time the machine was online.

## What happens when my credit reaches zero?

Nothing that runs is cut off. The most a job can cost is held from your credit when you deploy it, so it is paid for before it starts.

| | What happens |
|---|---|
| Jobs that run or wait | They go on to the end |
| New jobs on partners' machines | Refused, unless your free credit covers their whole time limit. A shorter limit needs less |
| Jobs on your own machines | They are free and always run |
| A booking | It ends when the next week cannot be paid. You are warned 3 days before |
| Files in your storage | They are yours. ComputeMesh does not touch them |

**Get a message before that.** Company admins are told once when the balance falls below €5. Change the amount under **Billing**, **Low credit message**, or leave it empty for no message. It comes by email where the server sends email, and to your chat if you connected one.

## Credit and payouts

During the preview, ComputeMesh records money but does not move it:

- **Consumers** use prepaid credit, which the operator adds.
- **Providers** see their earnings under **Billing**. How and when they are paid is agreed with the operator, outside ComputeMesh.
- Online card payment, automatic payouts and tax invoices are not built yet.
