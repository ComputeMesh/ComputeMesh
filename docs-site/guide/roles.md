# Roles and access

## People

A **company admin** accepts partners, manages machines and publishes the company profile. Other **members** run jobs and see the company's work.

## Access keys for programs

| Role | Can |
|---|---|
| Viewer | See jobs, results, machines, spending and partners |
| Jobs | Run and cancel jobs, read results |
| Manager | Both, plus machine price and sharing |

No key can accept partners, add or remove machines, add credit, or manage keys.

## Joining

The operator decides whether the public registration form is offered (`MESH_SIGNUP`). On a hosted server it is off by default. Set `MESH_TURNSTILE_SITEKEY` and `MESH_TURNSTILE_SECRET` to guard it with the Cloudflare Turnstile captcha. Cloudflare then sees the visitor's address, so name it in your privacy policy.

1. On the home page, choose **Register your company** and send your company name, your name and your work email.
2. The platform operator reviews the request under **Admin**.
3. On approval you are the company's first admin. The operator sends you a one-time password; you choose your own when you first sign in.

## Managing people

Company admins use **Team** to invite colleagues, set who runs jobs, who shares hardware and who is an admin, and remove people. An invitation shows a one-time password, which the admin passes on privately.

Removing someone signs them out, refuses them at once and revokes the access keys they made. You can let them back in. A company always keeps at least one admin.

## Offboarding a company

The operator can **suspend** a company under **Admin**. Its people and keys are refused, its unfinished jobs are cancelled, and its machines take no work. Nothing is deleted, so it can be reactivated; access keys must be made again.

With [email](./operations#email) set up, people are told when they are invited, removed or suspended. Passwords are never emailed. Permanent deletion of a company's data is not built.
