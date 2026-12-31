# Operate the platform

For the [operator](./participants) of a ComputeMesh server: notifications, limits, monitoring and updates. To install one first, see [Host your own server](./hosting).

## Notifications

Under **Settings → Notifications**, add a Slack, Teams or Mattermost webhook. You are told when a job finishes or fails, and when a machine has been offline for two minutes or comes back. For email, see [Email](./hosting#email).

Companies also get messages about low credit, planned maintenance, a machine that did not pass its check and a machine they wait for. Company admins receive them by email, and in the company's chat if one is connected.

## Choose your emails

Under **Settings**, **Notifications**, each person ticks the emails they want. A change is saved at once and counts only for you.

| Emails | Who can choose | At first |
|---|---|---|
| A job has finished, a job has failed, a machine is offline, a machine is back online | Everyone | Off |
| Partners, bookings, billing, planned maintenance, your machines, a free machine, company profile | Company admins | On |

- Emails about your account, such as an invitation, always arrive.
- The **Notifications** page and the company's chat are not affected.

## Status page

Everybody can open `/status`, without signing in. It shows whether the server works, how much of each of the last 90 days it worked, and the problems you reported.

- The server counts each minute in which it works. If the whole server is down, so is this page.
- Report a problem under **Administration**, **Status page**, and mark it as solved there. Do not name customers.
- The page says nothing about customers, machines or jobs.

## Company profiles

Under **Marketplace**, **Company profiles**, you answer the changes companies ask for, and correct a profile with **Edit**. Your correction, with a reason if you give one, is published only after the company accepts it. A company gets a message when you suggest, accept or decline something.

Before you accept a new name, check that the company may use it. ComputeMesh refuses only names that another company here already has.

## Data centre certificates

A provider's certificate waits under **Marketplace** until you have looked it up. Check the number with the company that issued it, and that it covers the data centre named. Do not rely on a picture or on the provider's own link alone. You can take the badge away at any time, and it disappears by itself after the certificate's last day.

## Activity log

Company admins see the last 100 changes made in their account under **Settings → Activity and data**: who, what and when. No account sees another's activity, and neither does the operator. The same applies to jobs, logs and results: each company sees only its own.

## Limits

Each account may have 100 jobs waiting or running. The operator changes this with `MESH_MAX_JOBS`.

Company registration accepts 5 requests an hour from one network address, and at most 200 can wait for approval. If the server is behind a proxy, set `MESH_CLIENT_IP_HEADER` to the header the proxy puts the caller's address in (for example `X-Forwarded-For`), or everyone shares one limit. A flood from many addresses must be stopped by a proxy or CDN in front of the server.

## Monitoring

| Address | Use |
|---|---|
| `/healthz` | Is the server working? |
| `/status` | What everybody sees about the server |
| `/metrics` | Job and machine counts in Prometheus format, for the operator's key |

## Agent updates

![Build and sign away from the server, publish, agents check every hour, and install only what carries your signature.](/agent-update.svg)

`tools/build-agents.sh` builds the agents and signs them. Installed agents check hourly, between jobs, and install only a newer build signed with the same key.

- Keep the signing key away from the server, on an encrypted disk. Whoever holds it can run code on every machine.
- Keep a second copy offline. If it is lost, installed agents cannot be updated and must be added again.
- Agents installed before this feature must be added again once.
- Agents inside imported Kubernetes clusters do not update themselves.

## Certificates

On the encrypted agent port, a machine renews its certificate by itself when it has less than a year left, at the next restart.
