# API reference

Everything in the web app uses the same HTTP API. During the preview it can change.

## Basics

- **Address:** `https://your-server/v1/...`, for example `https://computemesh.io/v1/me`
- **Sign-in:** send an [access key](./roles#access-keys-for-programs) in the `Authorization` header.
- **Format:** JSON in both directions. Logs are plain text.
- **Money:** millionths of a euro. `7200000` is €7.20.

```sh
export MESH_SERVER=https://computemesh.io
export MESH_API_KEY=cm_...
curl -H "Authorization: Bearer $MESH_API_KEY" "$MESH_SERVER/v1/me"
```

## Run a job

![Make an access key, send the job, ask for its state, and find the result in your storage.](/api-job.svg)

```sh
curl -X POST "$MESH_SERVER/v1/jobs" \
  -H "Authorization: Bearer $MESH_API_KEY" \
  -d '{
    "name": "word count",
    "image": "alpine@sha256:<digest>",
    "command": ["sh", "-c", "wc -w < /in/input > /out/result"],
    "cpu": 1, "mem_mb": 256, "disk_mb": 512, "timeout_s": 300,
    "arch": "amd64",
    "input_object": "assistant/text.txt",
    "output_object": "computemesh-results/count.txt"
  }'
```

The answer holds the job's number: `{"id": 42}`.

| Field | Meaning |
|---|---|
| `image` | Container image, pinned by digest |
| `type` | A ready-made task instead of `image` and `command`. `GET /v1/job-types` lists them |
| `command` | The command and its arguments |
| `cpu`, `mem_mb`, `disk_mb`, `gpus` | Size |
| `timeout_s` | Time limit in seconds, 24 hours at most. On a machine you have [booked](./bookings), until the booking ends |
| `arch` | `amd64` or `arm64` |
| `env` | Variables, each as `KEY=VALUE`. The task `sql` needs [`SQL` and takes `FORMAT`](./data-tools#run-sql-on-files) |
| `input_object`, `output_object` | Files in your connected storage |
| `input_folder`, `output_folder` | Folders there, instead: [one job for each file](./run-jobs#run-a-whole-folder-on-many-machines). `POST /v1/batches/ID/retry` and `/cancel` take the `id` you get back |
| `input_url`, `output_url` | Signed links, instead of connected storage |
| `node_id` | A particular machine. Leave it out for any that fits |
| `any_in_group` | With a booked `node_id`: run on whichever machine [booked together](./bookings#book-several-machines-together) with it is free |
| `nodes` | With a `node_id` you booked or own: run on so many machines [together](./teams), as `node-1`, `node-2` and so on. The answer's `id` is node-1's job |
| `max_price` | Highest hourly price |
| `country`, `max_latency` | Two-letter country code; longest latency in milliseconds |
| `allow_standard` | `true` also allows partners' gVisor machines |
| `interruptible` | `true` makes it a [Spot](./run-jobs#on-demand-and-spot) job. Otherwise it is On demand, where the operator offers that. Elsewhere every job is a Spot job |
| `volume` | Name of a [volume](./storage#volumes-keep-files-between-runs) |
| `ssh_key` | Your public key, to make the job a [pod](./pods) |
| `web_port` | The port of a [web app](./web-apps) in the job, from 1024 to 65535 |
| `allow_ips` | The only [addresses that may connect](./pods#who-can-connect) to it, such as `["203.0.113.7"]`. Empty is any |
| `model_object`, `keep_model` | A [model file](./storage#bring-your-own-model) in your storage; `true` keeps it on the machine for the next job |
| `keep_logs` | `true` stores the logs on a signal-only server |

## Main requests

| Request | Does | Smallest key role |
|---|---|---|
| `GET /v1/me` | Who the key belongs to, and what it may do | Viewer |
| `GET /v1/jobs` | Lists jobs | Viewer |
| `GET /v1/jobs/{id}` | One job, with its result if the server holds it | Viewer |
| `GET /v1/jobs/{id}/logs` | Its logs | Viewer |
| `POST /v1/jobs` | Runs a job | Jobs |
| `POST /v1/jobs/{id}/cancel` | Cancels it | Jobs |
| `POST /v1/jobs/{id}/allow` | Replaces `allow_ips`, also while it runs. An empty list is any address | Jobs |
| `POST /v1/jobs/{id}/finish` | Ends a running pod early and saves its volume | Jobs |
| `GET /v1/address` | The address this server sees you at | Viewer |
| `GET /v1/nodes` | Your machines, with the job on each as `run` | Viewer |
| `GET /v1/market` | Companies, offers and requests | Viewer |
| `POST /v1/market/incoming` | Answers or ends a partnership with a `company` that uses your machines: `accept` with `terms`, or neither to decline or end it. `{"company": "example-labs", "paused": true}` starts no new jobs of theirs, `false` resumes. `stop_jobs` also stops their running jobs after 2 minutes | Admin |
| `GET /v1/billing` | Balance and records | Viewer |
| `POST /v1/enroll-tokens` | Makes the one-time `token` that adds `count` machines, 50 at most. `group`, 40 characters at most, and `node_type`, up to 5 tags of 40 characters separated by commas, are optional and hold for all of them. `POST /v1/enroll-tokens/cancel` with the `token` ends it. A new machine waits until an admin approves it in the web app; keys cannot | Admin |
| `POST /v1/nodes/{id}/price` | Sets a machine's `price` and `spot_price`, and with `spot_only` whether it takes Spot jobs only | Manager |
| `POST /v1/nodes/{id}/reclaim` | Takes a machine back after 2 minutes; `{"cancel": true}` shares it again | Manager |
| `POST /v1/nodes/{id}/remove` | Removes a machine after 2 minutes; `{"cancel": true}` keeps it | Admin |
| `POST /v1/nodes/{id}/pods` | Sets the `host` and `port` for SSH, whether partners may use it (`on`), and `require_allow`: every job must list its addresses. An empty `host` turns SSH off | Manager |
| `POST /v1/nodes/{id}/check` | Checks whether a `port` on it can be reached from the internet | Manager |
| `GET /v1/bookings` | [Bookings](./bookings) and requests on both sides, with the offer made | Viewer |
| `POST /v1/bookings` | Offers a price for a machine: `node_id`, `days`, `price` for the whole time, `start` (a day in UTC or a time; empty is as soon as accepted), `message`, and `count` to book several machines of the same type, all or none. With `together`, only machines of its connected group that can run [one job together](./teams). The `price` is for all of them, and their bookings share a `group_id`. The reply says at once whether it was `booked` or `refused`; if neither, the provider answers | Manager |
| `POST /v1/bookings/{id}/accept` | Accepts the offer with this `offer_id`, for all machines of its group | Manager |
| `POST /v1/bookings/{id}/decline` | Declines, or takes your own offer back | Manager |
| `POST /v1/bookings/{id}/end` | Ends a booking with notice; `{"now": true}` ends it at once, providers only; `{"all": true}` ends all machines booked with it | Manager |
| `POST /v1/nodes/{id}/booking` | Whether a machine is `bookable`, whether offers are accepted automatically (`auto`), and its `prices`: a list of `days`, `start` and `least` per day. `group_from` machines or more cost `group_off` percent less. `same_type` sets it for all your machines of that type | Manager |
| `POST /v1/groups` | Puts your machines `node_ids` in the [group](./provider-machines#group-machines-in-one-private-network) `name`, and only them. An empty list ends it | Manager |
| `POST /v1/groups/check` | Checks whether the machines of the group `name` reach each other. `GET /v1/nodes` shows the result in `links` | Manager |
| `POST /v1/nodes/{id}/test` | Asks a machine to [check itself](./providers#the-machine-check) when it is next free | Manager |
| `POST /v1/nodes/{id}/maintenance` | [Plans maintenance](./provider-machines#plan-maintenance): `from`, `to` and `note`. `{"cancel": true}` cancels it | Manager |
| `POST /v1/nodes/{id}/trials` | Whether partners may [test a machine for free](./provider-offer#let-partners-test-it): `on` | Manager |
| `POST /v1/trials` | Starts a [free test](./run-jobs#test-a-machine-for-free) of a partner's machine: `node_id` | Jobs |
| `GET /v1/trials` | Your tests of the last 30 days and what they measured | Viewer |
| `GET /v1/watches` | The machines you [wait for](./run-jobs#wait-for-a-machine) | Viewer |
| `POST /v1/watches` | Waits for one: any of `gpu_model`, `gpu_mem_mb`, `gpus`, `cpu`, `mem_mb` and `max_price` | Jobs |
| `DELETE /v1/watches/{id}` | Stops waiting | Jobs |
| `POST /v1/billing/rules` | Sets the [billing rules](./pricing#billing-rules): `fee_percent`, `unit` (1, 60 or 3600 seconds) and `least` (seconds) | Operator |
| `POST /v1/billing/warning` | Sets the balance below which you get a message, as `amount`. 0 is never | Admin |
| `GET /v1/market/invitations` | Your open [invitations](./provider-offer#invite-companies) to companies that are not here yet | Admin |
| `POST /v1/market/invitations` | Invites a company that is here by its short name, as `company`; `"end": true` takes that back. New companies can only be invited in the app | Admin |
| `DELETE /v1/market/invitations/{id}` | Takes back an invitation to a new company | Admin |
| `POST /v1/market/profile` | Asks for a change of the [company profile](./provider-offer#your-company-profile): `name`, `legal_name`, `country`, `location` (the city), `website`, `contact` and `about`. Send every field. The operator accepts it first | Admin |
| `POST /v1/market/profile/answer` | Answers a change the operator suggested: `hash` from `profile_new` in `GET /v1/market`, and `accept` | Admin |
| `POST /v1/market/certificate` | Sends a [data centre certificate](./provider-offer#show-a-data-centre-certificate): `kind`, `issuer`, `number`, `site`, `until` such as `2028-06-30`, and `link`. `{"remove": true}` removes it | Admin |
| `GET /v1/status` | Whether the server works, and past problems. Needs no key | None |
| `POST /v1/storage/check` | [Tests a storage connection](./storage#test-the-connection): `list`, `write`, `read`, `delete` and `folder`, with `"saved": true` for the connected one or the fields of a new one. Answers with `ok` and `text` for each test | Admin |
| `POST /v1/market/logo` | Sets the company's logo: `image` as base64 PNG or JPEG. Empty removes it | Admin |
| `POST /v1/export` | [Downloads your company's data](./data-protection#download-your-data) | Admin |

## Job states

`pending` → `assigned` → `running` → `succeeded`, `failed` or `cancelled`. While a job is pending, `waiting` says why.

## Errors

The status code says what kind of problem it is, and the body explains it in one sentence.

| Code | Meaning |
|---|---|
| 400 | Something in the request is not valid |
| 401 | The key is missing, wrong, ended or revoked |
| 402 | Not enough credit |
| 403 | The key's role or your account does not allow it |
| 404 | Not found, or not yours |
| 409 | Something else is using it, or has changed it |
| 429 | Too many jobs waiting, or too many requests |
