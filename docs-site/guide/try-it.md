# Try it on your computer

![A demo with simulated jobs, a real server on your computer, or your own server for several companies.](/try-ways.svg)

## Demo: no setup

You need [Go](https://go.dev/dl/) 1.26.5 or later. Jobs are **simulated**: no container runs, and nothing is kept.

```sh
git clone https://github.com/ComputeMesh/ComputeMesh.git
cd ComputeMesh
go run ./cmd/demo
```

Open the link it prints. Press Ctrl+C to stop.

## A real server with Docker

You need Docker with Compose 2.24 or later. This starts the server and its database, and builds the programs that machines download.

```sh
git clone https://github.com/ComputeMesh/ComputeMesh.git
cd ComputeMesh
docker compose up -d --build --wait      # the first time takes several minutes
docker compose exec api cat /home/mesh/.computemesh/api.key    # your sign-in key
```

Open `http://localhost:8080` and sign in with the key. If that port is taken, put `MESH_LOCAL_PORT=8090` in front of `docker compose up`.

Then choose **Add servers** and run the command it shows on the same computer. Under **Hardware**, compare its number and choose **Approve**. [Supported platforms](./platforms) lists what each system needs. Now you can [run a job](./run-jobs).

| To | Run |
|---|---|
| Stop it and keep your data | `docker compose down` |
| Start it again, also after an update | `docker compose up -d --build --wait` |
| Delete it with all its data | `docker compose down -v` |
| See what the server reports | `docker compose logs api` |

- Only your own computer can reach it. The key is made at the first start and stays in a Docker volume.
- After an update, run the **Add servers** command again on your machine: each build signs its programs with a new key.
- Notebooks, single sign-on, companies and billing are not part of this setup.

## Without Docker for the server

To change the code, run the server directly. You need Go and a PostgreSQL:

```sh
docker run -d --name mesh-db -p 127.0.0.1:5432:5432 -e POSTGRES_PASSWORD=dev -e POSTGRES_DB=mesh postgres:17-alpine
export DATABASE_URL="postgres://postgres:dev@127.0.0.1:5432/mesh?sslmode=disable"
export MESH_API_KEY=$(openssl rand -hex 16)
echo "$MESH_API_KEY"       # you sign in with this
sh tools/build-agents.sh   # builds the agent that machines download
go run ./cmd/api           # then open http://127.0.0.1:8080
```

The database password `dev` is for this local test only.

For several companies, with HTTPS and single sign-on, [host your own server](./hosting).
