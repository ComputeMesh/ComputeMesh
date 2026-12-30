# Operate the platform

For the [operator](./participants) of a ComputeMesh server: notifications, limits, monitoring and updates. To install one first, see [Host your own server](./hosting).

## Notifications

Under **Settings → Notifications**, add a Slack, Teams or Mattermost webhook. You are told when a job finishes or fails, and when a machine has been offline for two minutes or comes back. For email, see [Email](./hosting#email).

## Activity log

Company admins see the last 100 changes made in their account under **Settings → Activity and data**: who, what and when. No account sees another's activity, and neither does the operator. The same applies to jobs, logs and results: each company sees only its own.

## Limits

Each account may have 100 jobs waiting or running. The operator changes this with `MESH_MAX_JOBS`.

Company registration accepts 5 requests an hour from one network address, and at most 200 can wait for approval. If the server is behind a proxy, set `MESH_CLIENT_IP_HEADER` to the header the proxy puts the caller's address in (for example `X-Forwarded-For`), or everyone shares one limit. A flood from many addresses must be stopped by a proxy or CDN in front of the server.

## Monitoring

| Address | Use |
|---|---|
| `/healthz` | Is the server working? |
| `/metrics` | Job and machine counts in Prometheus format, for the operator's key |

## Agent updates

`tools/build-agents.sh` builds the agents and signs them. Installed agents check hourly, between jobs, and install only a newer build signed with the same key.

- Keep the signing key away from the server, on an encrypted disk. Whoever holds it can run code on every machine.
- Keep a second copy offline. If it is lost, installed agents cannot be updated and must be added again.
- Agents installed before this feature must be added again once.
- Agents inside imported Kubernetes clusters do not update themselves.

## Certificates

On the encrypted agent port, a machine renews its certificate by itself when it has less than a year left, at the next restart.
