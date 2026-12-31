---
aside: false
pageClass: wide-page
---

# Data protection

What ComputeMesh stores, where it goes and who can see it. This page describes the software. The legal terms of a server come from whoever operates it.

![In signal-only mode, files go directly between your storage and the machine. In default mode they pass through the server.](/arch-data.svg)

## What the server stores

| Data | Purpose | Encrypted by the application |
|---|---|---|
| Name, email address, company, role | Accounts and sign-in | No |
| Company profile, logo, data centre certificate and agreements | Partnerships | No |
| Machines you wait for | One message when such a machine is free. Then deleted | No |
| Results of the machine check | Shown to the owner and partners | No |
| How long a machine was online each day | Shown to who can see the machine. Deleted after 30 days | No |
| How busy a machine was: CPU, memory, disk and graphics card | Graphs for its owner only. Deleted after 24 hours | No |
| Private addresses of machines in a group | Checking their private network, and connecting a job that runs on several of them. Deleted within minutes after the check or the job | No |
| Booking offers, their messages and who made them | Agreeing on a booking | No |
| Job name, image, command, size, times | Running and showing jobs | No |
| Job environment variables | Given to the job | Yes, and erased when the job ends |
| Job logs | Shown to the consumer | Yes. In signal-only mode, kept only if you ask |
| Input and result files | Default mode only | No |
| A machine's public address, and whether it can be reached | Shown to its owner, to offer SSH. The address is deleted when the machine is removed | No |
| Public SSH keys and their names | Choosing one when you deploy | No. They are not secret |
| Addresses you allow to connect to a job | Given to the machine that runs it | No |
| Addresses a job's machine turned away | Shown to the job's company for 15 minutes, in memory only | Not stored |
| Storage keys, CI tokens, webhook addresses | Features you connect | Yes |
| Machine size, country and latency | Matching jobs | No |
| Charges and credit | Billing records | No |
| Activity log | Who changed what, and when | No |

All connections from browsers and machines to a hosted server use HTTPS. See [What is encrypted](./security#what-is-encrypted).

## Who can see it

| Who | Sees |
|---|---|
| Your company | Its own jobs, machines, spending and activity |
| A partner whose machine runs your job | The job, its files and variables, because it runs there |
| The owner of that machine, in the app | Your company's name, the job's size, its start and time limit, and whether it is Spot. Not its name, command or files |
| Partner companies | Your company profile. In a booking, also your offers and messages, but not who made them |
| The server's operator | Companies, machines and balances in the app. Whoever controls the server can technically reach what it stores |

## How long it is kept

- **On the machine:** a job's files are deleted when it ends, its [model file](./storage#bring-your-own-model) too unless you chose to keep it. If the machine stopped in the middle of a job, its agent deletes what is left when it starts again, before it takes another job. If files cannot be deleted, the machine takes no more jobs until they are. When a machine is removed, its agent also deletes the models kept on it. Container images can stay cached.
- **On the server:** the operator can set a number of days after which job details, logs and activity are [deleted automatically](./hosting#deleting-old-data). Billing records stay. Without that setting, they are kept.
- **Invitations:** the name and address of a [contact you invite](./provider-offer#invite-companies) are deleted when the invitation is used, declined, taken back or over, at the latest after 14 days. A registration keeps them until the operator decides.
- **In your storage:** you decide.
- **In backups:** as long as the operator keeps them.

Ask the operator which periods apply. Deleting one company's data completely is not automated yet.

## Download your data

A company admin can take a copy at any time: open **Settings**, **Activity and data**, and choose **Download data**. Programs use `POST /v1/export` with an [Admin key](./roles#access-keys-for-programs).

- **Included:** company profile, logo, people, partners and agreements, bookings, machines, jobs, billing, access key names, notifications and activity, as one JSON file.
- **Left out:** passwords, keys, tokens, webhook addresses, job variables, job logs and job files. Files in your own storage are already yours. Download results and logs that a server holds from each job's page.
- The file contains names and email addresses, so keep it private. The activity log shows who downloaded it.

## Where work runs

You can require a [country or EU only](./placement). Each machine shows where its country comes from: its cloud provider, its owner, or an operator's check. A location that is not verified is not proof.

## Personal data

- Do not send personal, sensitive or regulated data to another company's machine during the preview.
- On your own machines, job files stay between your storage and your hardware.
- Between companies, personal data normally needs a data processing agreement. ComputeMesh does not create one for you.
