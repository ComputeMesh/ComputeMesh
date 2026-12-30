# Pricing and billing

**The provider and the consumer agree the price.** The provider sets an hourly price for each machine, and the consumer sees it before running anything on it. Running a job there accepts that price.

## How billing works

- Billed per second of running time, at least one minute.
- The price is fixed when you deploy.
- The most a job could cost is held from your credit until it ends.
- A job whose own program fails, or runs out of time, memory or disk space, is charged for the time it used. It runs once and is not tried again.
- If the machine is at fault, or its owner takes it back, the run is free. Work on your own machines is always free.
- ComputeMesh keeps a platform fee from each paid job.
- A rented cluster is billed until released, including the time it takes to start.

::: info Payments
Credit is prepaid and added by the platform operator. Online card payment and automatic payouts are not built yet.
:::
