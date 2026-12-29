# Try it on your computer

## Demo: no setup

You need [Go](https://go.dev/dl/) 1.26.5 or later. Jobs are **simulated**: no container runs, and nothing is kept.

```sh
git clone https://github.com/ComputeMesh/ComputeMesh.git
cd ComputeMesh
go run ./cmd/demo
```

Open the link it prints. Press Ctrl+C to stop.

## Real jobs on your Mac

You also need Docker and [Lima](https://lima-vm.io). In the project folder:

```sh
docker run -d --name mesh-db -p 127.0.0.1:5432:5432 -e POSTGRES_PASSWORD=dev -e POSTGRES_DB=mesh postgres:17-alpine
export DATABASE_URL="postgres://postgres:dev@127.0.0.1:5432/mesh?sslmode=disable"
export MESH_API_KEY=$(openssl rand -hex 16)
echo "$MESH_API_KEY"       # you sign in with this
sh tools/build-agents.sh   # builds the agent that machines download
go run ./cmd/api           # then open http://127.0.0.1:8080
```

Sign in, choose **Add your hardware** and run the command it shows. Then [run a job](./run-jobs).

The database password `dev` is for this local test only.

For several companies, with HTTPS and single sign-on, [host your own server](./hosting).
