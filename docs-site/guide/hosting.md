---
aside: false
pageClass: wide-page
---

# Host your own server

Run ComputeMesh for your own company or for a group of partners. You are then the [operator](./participants): you admit companies, set the rules and look after the server. [Use it inside your company](./internal-use) explains the choices for departments and closed groups.

## Install

`deploy/hosted` runs ComputeMesh on one Linux server with Docker: the server, PostgreSQL, sign-in and a proxy that gets HTTPS certificates by itself.

![A proxy with HTTPS certificates stands in front of ComputeMesh and Keycloak. Each has its own database. Backups are encrypted before they leave the server.](/arch-hosting.svg)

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
- **`MESH_BILLING=0`** switches prices off, for use inside one company.
- **`MESH_RETENTION_DAYS`** deletes old data. See [Deleting old data](#deleting-old-data).
- **Backups:** see [Backups](#backups).
- **Documentation:** build `docs-site` (`npm ci && npm run build`), copy `.vitepress/dist` to `deploy/hosted/docs`, and add a DNS record for `docs.`.
- **Machine downloads:** run `tools/build-agents.sh` where Go is installed, and copy `bin/dist` to the server. Keep the signing key off the server.
- **Not included:** notebooks (they need a wildcard certificate), the separate encrypted agent port, monitoring and payments.

::: warning Before real customers
This setup has no monitoring of its own, and ComputeMesh has had no outside security review. You also need terms of service and a privacy policy.
:::

## Signal only

![In signal-only mode, files go directly between your storage and the machine. In default mode they pass through the server.](/arch-data.svg)

Set `MESH_SIGNAL_ONLY=1` in `.env` to keep job data off the server, which then only arranges what runs where.

- **Jobs** take input from your storage or a link and write the result there. A job can also run without either, and then no result is kept. Uploads are refused.
- **Logs** are not stored, unless whoever deploys a job chooses to keep them. They then pass through the server and are stored encrypted.
- **Off:** notebooks, model endpoints, rented clusters, and splitting or checking a job, because their data would pass through the server.

The server still holds names, sizes, times, prices, environment variables and the keys of connected storage. The web page hides these choices.

## Billing rules

Sign in as the operator and open **Billing** to set the platform fee and [how time is billed](./pricing#billing-rules).

## On demand jobs

By default, every job on another company's machine gives way when its provider takes the machine back. Set `MESH_ON_DEMAND=1` in `.env` to let consumers choose [On demand](./run-jobs#on-demand-and-spot) jobs too, which run to their end, and providers set a second price. Providers who shared a machine while this was off keep lending it for Spot jobs only, until they choose otherwise.

## Web apps

[Web apps in pods](./web-apps) need a domain of their own. The server answers DNS for it, so each app gets a name that leads straight to its machine, and gets each machine a certificate from Let's Encrypt.

1. Register a **separate domain**, used for nothing else, such as `example-apps.com`. Consumers' apps run under it, so do not use your main domain.
2. Delegate it, or a subdomain such as `run.example-apps.com`, to this server with one `NS` record that names your server, such as `mesh.example.com`.
3. Open port 53, UDP and TCP, in the server's firewall. The port must be free on the server.
4. Set `WEB_DOMAIN` in `.env` and start with both files:

```sh
docker compose -f compose.yaml -f web-apps.yaml up -d
```

By switching this on you accept the certificate authority's terms. Let's Encrypt limits new certificates per domain and week; each machine needs one. For many machines, ask for a higher limit.

Machines' addresses can be looked up through these names, and the names of machines appear in public certificate logs as numbers, such as `*.m7.run.example-apps.com`.

## Backups

`deploy/hosted/backup.sh DIRECTORY` saves both databases, stored files, keys and settings. `deploy/hosted/nightly.sh s3://BUCKET/backups` does the same, encrypts every file and uploads it to object storage. Run it from a daily timer.

1. On your own computer, not the server, run `backup-key.sh`. It makes `backup.key` and `backup.crt`.
2. Copy only `backup.crt` to `deploy/hosted` on the server. `nightly.sh` refuses to run without it.
3. Keep `backup.key` and its password safe, with a second copy. Without them no backup can be opened.

The server cannot open its own backups, so someone who breaks into it cannot read the old ones. To open a file, with OpenSSL 3:

```sh
openssl cms -decrypt -binary -inform DER -inkey backup.key -in FILE.enc -out FILE
```

Keep the bucket private all the same.

### Restore a backup

You need a new server with Docker and the same version of ComputeMesh, on which `init.sh` has **not** been run.

1. On your own computer, open the four files of one backup with the command above: `computemesh-….dump`, `keycloak-….dump`, `files-….tar.gz` and `env-…`. Copy them to one directory on the new server.
2. On the new server:

```sh
cd deploy/hosted
./restore.sh /path/to/backup          # databases, files, keys and settings
docker compose up -d
```

3. Point the DNS records to the new server. Sign-ins, companies, machines and access keys are as they were at the time of the backup, and machines connect again by themselves.
4. Delete the opened files. They hold passwords and keys.

`restore.sh` stops if ComputeMesh is already set up on the server, so it cannot overwrite anything. Try a restore on a spare server from time to time. Do not point the DNS records to it, and set `MESH_SMTP_URL=` in its `.env` before you start it, so that it sends no email.

## Deleting old data

Set `MESH_RETENTION_DAYS` to delete the details of jobs that ended more than that many days ago: name, command, settings, logs, uploaded input and result files on the server. Activity log entries of that age are deleted too. Charges stay, because accounts need them. Files in a consumer's own storage are not touched. `0` keeps everything.

## Upgrade an older server

Servers set up before the database logins were split use one login for everything. Make a backup, then:

```sh
./split-database.sh                   # one login for the server, one for sign-in
docker compose up -d --build
docker compose run --rm setup         # asks the operator for a second factor
```

Set `ADMIN_IPS` in `.env` first: without it, `MESH_API_KEY` works only on the server itself.

## Email

Set a mail server to send email. Without one, no email is sent.

```sh
MESH_SMTP_URL=smtp://user:password@mail.example.com:587   # or smtps://...:465
MESH_SMTP_FROM='ComputeMesh <no-reply@example.com>'
MESH_PUBLIC_URL=https://mesh.example.com                  # link put in emails
```

- Each person [chooses their emails](./operations#choose-your-emails) under **Settings**, **Notifications**. They go only to the address the person signs in with.
- Approval or refusal of a registration, being added to or removed from a company, and suspension are emailed automatically.
- A provider can have an [invitation](./provider-offer#invite-companies) emailed to a company that is not here yet.
- Company admins are emailed when another company asks to use their machines, and when a request is answered.
- Each email says why it was sent and has a button to the page it is about. The logo is inside the email, so nothing is loaded from the internet.
- Passwords are never emailed. New people get a link to choose their own.
- The connection is always encrypted, except to a mail server on the same computer. A message that fails is retried up to five times.

## Notebooks in production

Notebooks are served on their own port (`MESH_APPS_LISTEN`, default `127.0.0.1:8082`), and each one under its own host name, `nb<job>.<domain>`. By default this works only on the server's own computer, as `localhost`. For other users, point a wildcard DNS name at an HTTPS proxy in front of that port, keep the `Host` header, allow WebSockets, and set `MESH_APPS_DOMAIN` to the domain. Use a domain separate from the dashboard's.
