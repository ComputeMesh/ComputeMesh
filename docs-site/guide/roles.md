# Roles and access

## People

A **company admin** accepts partners, manages machines and publishes the company profile. Other **members** run jobs and see the company's work.

## Access keys for programs

![Four roles: Viewer, Jobs, Manager and Admin. Each can do everything the one before can, and more.](/key-roles.svg)

| Role | Can |
|---|---|
| Viewer | See jobs, results, machines, spending and partners, but not a job's variables |
| Jobs | Everything a Viewer can, plus run and cancel jobs |
| Manager | Everything Jobs can, plus machine price, sharing, checks and maintenance, and [bookings](./bookings): prices, offers, answers and ending |
| Admin | Everything the company can do: partnerships, machines, team, access keys, storage, profile and listing. Only a company admin can create one |

A Jobs or Manager key reads only the `assistant/` folder of your storage and writes results only to `computemesh-results/`.

**Keys end.** When you create one, choose 30 days, 90 days, a year, or until revoked. The list shows when each key ends.

**Treat an Admin key like your own sign-in.** It can invite company admins and create more keys, and revoking it does not undo that. After a leak, also check the Team page and the key list. An agreement accepted with a key is recorded as accepted by an access key.

## Joining

On a hosted server, companies join **by invitation**, from the operator or from [a provider](./provider-offer#invite-companies).

1. The operator opens **Administration**, selects **Add company**, enters the company name and its first admin, and chooses whether it runs jobs, shares hardware, or both.
2. That person gets an email with a link and chooses a password. On a server without email, the operator passes on a one-time password privately.
3. They sign in and invite colleagues under **Team**.

When a provider invites a company, its contact registers with the link from the email, and the operator approves the request under **Administration**, which shows who invited the company.

A self-hosted server can also offer a public registration form (`MESH_SIGNUP`; hosted servers have it off). The operator approves each request under **Administration**. The form limits requests per network address, but has no human check, so keep it off where strangers can flood it.

## Managing people

Company admins use **Team** to invite colleagues. **Edit access** next to a person sets whether they run jobs, share hardware or are an admin, and removes them. The person gets an email with a link to choose a password. Without email on the server, the admin passes on a one-time password privately.

Removing someone signs them out, refuses them at once and revokes the access keys they made, and the keys made with those. You can let them back in. A company always keeps at least one admin.

## Offboarding a company

The operator can **suspend** a company under **Administration**. Its people and keys are refused, its unfinished jobs are cancelled, and its machines take no work. Nothing is deleted, so it can be reactivated; access keys must be made again.

With [email](./hosting#email) set up, people are told when they are invited, removed or suspended. Passwords are never emailed. Permanent deletion of a company's data is not built.
