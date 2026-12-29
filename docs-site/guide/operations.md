# Running ComputeMesh

## Notifications

Under **Settings → Notifications**, add a Slack, Teams or Mattermost webhook. You are told when a job finishes or fails, and when a machine has been offline for two minutes or comes back. For email, see [Email](#email).

## Activity log

Company admins see the last 100 changes made in their account under **Settings → Activity**: who, what and when. No account sees another's activity, and neither does the operator. The same applies to jobs, logs and results: each company sees only its own.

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

## Notebooks in production

Notebooks are served on their own port (`MESH_APPS_LISTEN`, default `127.0.0.1:8082`), and each one under its own host name, `nb<job>.<domain>`. By default this works only on the server's own computer, as `localhost`. For other users, point a wildcard DNS name at an HTTPS proxy in front of that port, keep the `Host` header, allow WebSockets, and set `MESH_APPS_DOMAIN` to the domain. Use a domain separate from the dashboard's.

## Email

Set a mail server to send email. Without one, no email is sent.

```sh
MESH_SMTP_URL=smtp://user:password@mail.example.com:587   # or smtps://...:465
MESH_SMTP_FROM='ComputeMesh <no-reply@example.com>'
MESH_PUBLIC_URL=https://mesh.example.com                  # link put in emails
```

- People turn on job and machine emails under **Settings**, Notifications. They go only to the address the person signs in with.
- Approval or refusal of a registration, being added to or removed from a company, and suspension are emailed automatically.
- Passwords are never emailed. Give first passwords to people yourself.
- The connection is always encrypted, except to a mail server on the same computer. A message that fails is retried up to five times.

## Host it on a server

`deploy/hosted` runs ComputeMesh on one Linux server with Docker: the server, PostgreSQL, sign-in and a proxy that gets HTTPS certificates by itself.

**You need** a server with at least 4 GB of memory, a domain, DNS records for `mesh.example.com` and `auth.mesh.example.com` pointing to it, and ports 80 and 443 open.

```sh
cd deploy/hosted
./init.sh mesh.example.com            # writes passwords to .env
# edit .env: OPERATOR_EMAIL, ADMIN_IPS and the mail settings
docker compose up -d --build
docker compose run --rm setup         # creates the operator sign-in
docker compose up -d                  # restarts the server and its proxy
```

The first start of the sign-in service takes several minutes. The operator signs in as `operator` with `KC_OPERATOR_PASSWORD` from `.env` and must change it at once. They must also set up a second factor with an authenticator app.

- **`ADMIN_IPS`** lists the addresses, separated by spaces, that may open the sign-in administration and use `MESH_API_KEY`. From anywhere else both are refused.
- **`MESH_RETENTION_DAYS`** deletes old data. See [Deleting old data](#deleting-old-data).

- **Backups:** see [Backups](#backups).
- **Documentation:** build `docs-site` (`npm ci && npm run build`), copy `.vitepress/dist` to `deploy/hosted/docs`, and add a DNS record for `docs.`.
- **Machine downloads:** run `tools/build-agents.sh` where Go is installed, and copy `bin/dist` to the server. Keep the signing key off the server.
- **Not included:** notebooks (they need a wildcard certificate), the separate encrypted agent port, monitoring and payments.

::: warning Before real customers
This setup runs the preview at computemesh.io. It is backed up nightly. It has no monitoring yet, and ComputeMesh has had no outside security review. You also need terms of service and a privacy policy.
:::

## Signal only

Set `MESH_SIGNAL_ONLY=1` in `.env` to keep job data off the server, which then only arranges what runs where.

- **Jobs** take input from your storage or a link and write the result there. A job can also run without either, and then no result is kept. Uploads are refused.
- **Logs** are not stored, unless whoever deploys a job chooses to keep them. They then pass through the server and are stored encrypted.
- **Off:** notebooks, model endpoints, rented clusters, and splitting or checking a job, because their data would pass through the server.

The server still holds names, sizes, times, prices, environment variables and the keys of connected storage. The web page hides these choices.

## Backups

`deploy/hosted/backup.sh DIRECTORY` saves both databases, stored files, keys and settings. `deploy/hosted/nightly.sh s3://BUCKET/backups` does the same, encrypts every file and uploads it to object storage. Run it from a daily timer.

1. On your own computer, not the server, run `backup-key.sh`. It makes `backup.key` and `backup.crt`.
2. Copy only `backup.crt` to `deploy/hosted` on the server. `nightly.sh` refuses to run without it.
3. Keep `backup.key` and its password safe, with a second copy. Without them no backup can be opened.

The server cannot open its own backups, so someone who breaks into it cannot read the old ones. To open a file, with OpenSSL 3:

```sh
openssl cms -decrypt -binary -inform DER -inkey backup.key -in FILE.enc -out FILE
```

Keep the bucket private all the same, and test a restore from time to time.

## Deleting old data

Set `MESH_RETENTION_DAYS` to delete the details of jobs that ended more than that many days ago: name, command, settings, logs, uploaded input and result files on the server. Activity log entries of that age are deleted too. Charges stay, because accounts need them. Files in a customer's own storage are not touched. `0` keeps everything.

## Upgrade an older server

Servers set up before the database logins were split use one login for everything. Make a backup, then:

```sh
./split-database.sh                   # one login for the server, one for sign-in
docker compose up -d --build
docker compose run --rm setup         # asks the operator for a second factor
```

Set `ADMIN_IPS` in `.env` first: without it, `MESH_API_KEY` works only on the server itself.
