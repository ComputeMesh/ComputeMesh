# Pricing and billing

ComputeMesh has no price list of its own. **Each provider sets an hourly price for each machine**, and the consumer sees it before running anything. Running a job there accepts that price. To have a machine for days or months, the two companies [agree on a price](./bookings) for the whole time.

## Who pays whom

| | Consumer | Provider | Operator |
|---|---|---|---|
| **Pays** | The time its jobs use on partners' machines, and its bookings | The platform fee, taken from each paid job | The cost of running the platform |
| **Receives** | Computing power | The price minus the platform fee | The platform fee |
| **Free of charge** | Jobs on its own machines, and runs that fail because of the machine | Jobs on its own machines | |

The fee is a fixed share of each charge. The app shows providers what they receive before they save a price. [A complete example](./example#what-it-costs) shows what a job costs.

## How billing works

- Billed per second of running time, at least one minute.
- The price is fixed when you deploy.
- The most a job could cost is held from your credit until it ends.
- A job whose own program fails, or runs out of time, memory or disk space, is charged for the time it used. It runs once and is not tried again.
- If the machine is at fault, or its owner takes it back, the run is free. Work on your own machines is always free.
- ComputeMesh keeps a platform fee from each paid job.
- A rented cluster is billed until released, including the time it takes to start.

## How bookings are billed

A [booking](./bookings#pay-for-a-booking) is paid each week in advance, also for days without a job, and its jobs cost nothing more. The provider is paid after each week, for the time the machine was online.

## Credit and payouts

During the preview, ComputeMesh records money but does not move it:

- **Consumers** use prepaid credit, which the operator adds.
- **Providers** see their earnings under **Billing**. How and when they are paid is agreed with the operator, outside ComputeMesh.
- Online card payment, automatic payouts and tax invoices are not built yet.
