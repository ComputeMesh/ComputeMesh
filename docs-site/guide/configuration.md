# Server settings

The server reads its settings from environment variables. With [`deploy/hosted`](./hosting), most come from the `.env` file. Restart the server after a change.

## Required

| Setting | Meaning |
|---|---|
| `DATABASE_URL` | Address of the PostgreSQL database |
| `MESH_API_KEY` | The operator's fixed key, at least 16 characters |

## Address and sign-in

| Setting | Default | Meaning |
|---|---|---|
| `MESH_PORT` | `8080` | Port on the server itself. Put an HTTPS proxy in front |
| `MESH_PUBLIC_URL` | | Address people use, for links in emails |
| `MESH_OIDC_ISSUER` | | Address of the sign-in service |
| `MESH_KC_CLIENT_SECRET` | | Lets the server manage people in Keycloak |
| `MESH_ADMIN_IPS` | any | Addresses where `MESH_API_KEY` works, separated by spaces. In `deploy/hosted`: `ADMIN_IPS` |
| `MESH_CLIENT_IP_HEADER` | | Header in which your proxy passes on the caller's address |

## Features

| Setting | Default | Meaning |
|---|---|---|
| `MESH_SHARE` | off | `1` lets companies share machines |
| `MESH_BILLING` | off | `1` switches on prices and credit |
| `MESH_SIGNUP` | on | `0` closes public registration. `deploy/hosted` closes it |
| `MESH_CONFIDENTIAL` | off | `1` allows [confidential jobs](./confidential), which are in development. Leave it off |
| `MESH_SIGNAL_ONLY` | off | `1` keeps [job data off the server](./hosting#signal-only) |
| `MESH_MAX_JOBS` | `100` | Jobs waiting or running for each account |
| `MESH_RETENTION_DAYS` | `0` | Days until [old data is deleted](./hosting#deleting-old-data). `0` keeps it |
| `MESH_COMMUNITY` | off | `1` lets any machine take jobs marked as public data, without a partnership |
| `MESH_GAIAX_DIR` | | Folder with signed Gaia-X files to publish |
| `MESH_CI_ALLOW_HOSTS` | | Self-hosted GitLab servers on private networks, separated by commas |
| `MESH_GITLAB_URL` | `https://gitlab.com` | The GitLab server used when a connection names none |

## Email

| Setting | Meaning |
|---|---|
| `MESH_SMTP_URL` | Mail server, for example `smtp://user:password@mail.example.com:587` |
| `MESH_SMTP_FROM` | Sender of the emails |

## More ports

| Setting | Default | Meaning |
|---|---|---|
| `MESH_AGENT_LISTEN` | off | [Encrypted port](./architecture#encrypted-agent-connections) for machines, for example `:8443` |
| `MESH_AGENT_HOSTS` | | Names or addresses machines use for that port |
| `MESH_AGENT_URL` | | Address that imported Kubernetes clusters use, if it differs |
| `MESH_APPS_LISTEN` | `127.0.0.1:8082` | Port for [notebooks](./hosting#notebooks-in-production) |
| `MESH_WEB_DOMAIN` | | Domain for [web apps in pods](./hosting#web-apps); empty switches them off |
| `MESH_WEB_NS` | | This server's own name, outside that domain |
| `MESH_WEB_DNS` | `:53` | Where the server answers DNS for that domain |
| `MESH_ACME_DIRECTORY` | Let's Encrypt | Address of another certificate authority |
| `MESH_ACME_CA` | | File with that authority's own root certificate |
| `MESH_APPS_DOMAIN` | | Domain for notebooks |

## On a provider's machine

| Setting | Meaning |
|---|---|
| `MESH_STORAGE_ALLOW_HOSTS` | Storage servers on private networks that the agent may reach |
