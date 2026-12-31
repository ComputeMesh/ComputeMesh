# Job, pod or booking

Three ways to use a partner's machine. They differ in how you work, how long you keep the machine and how you pay.

![For days and for you alone: a booking. To work by hand: a pod. Otherwise: a job.](/choose.svg)

| | Job | Pod | Booking |
|---|---|---|---|
| What it is | A program that reads a file and writes a result | A job you open with `ssh` | A machine for your company alone |
| Good for | Work that runs by itself | Trying things out by hand | Weeks of steady work |
| Lasts | Until the program ends, 24 hours at most | Until you finish it, 24 hours at most | 1 day to 12 months |
| You pay | Per second, at least one minute | Per second, at least one minute | The agreed price, also when you do not use it |
| The provider needs the machine back | 2 minutes' notice | 2 minutes' notice | 7 days' notice |
| Your files afterwards | The result, in your storage | What you put in a [volume](./storage#volumes-keep-files-between-runs) | As for the jobs you run on it |
| Needs | Any machine that fits | A machine that [offers SSH](./pods) | A provider that takes [bookings](./bookings) |

Jobs and pods both run on a booked machine too, and cost nothing more there.

## What it costs: an example

These prices are invented. On ComputeMesh, each provider sets its own. Say that a machine costs €0.60 per hour:

| You need | Choose | Cost |
|---|---|---|
| 20 files converted, 3 minutes each | 20 jobs | 20 × 3 minutes = 1 hour: **€0.60** |
| A shell for one working day | A pod for 8 hours | 8 × €0.60 = **€4.80** |
| The machine for two weeks, day and night | A booking of 14 days | At the hourly price: 336 × €0.60 = €201.60. The provider might ask **€120** for a booking |

**When does a booking pay off?** Divide its price by the hourly price. Here, €120 ÷ €0.60 = 200 hours. If you use the machine for more than 200 of the 336 hours, the booking costs less. If you use it for less, single jobs cost less, but they come without a machine that is kept for you.

## Not sure?

Start with a job. It needs no agreement beyond the partnership, and a one-minute test at this price costs €0.01. Your own machines are free for all of these.

See [Pricing and billing](./pricing).
