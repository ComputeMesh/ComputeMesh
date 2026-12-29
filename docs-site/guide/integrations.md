# CI/CD and AI assistants

## CI/CD

Connect a GitHub repository or a GitLab project (including a self-hosted GitLab) on the **CI/CD** page. ComputeMesh then starts a one-time runner on your machines for each waiting build. Public repositories are refused.

## Command line

The `mesh` command submits and follows jobs, and connects `kubectl` to a [rented cluster](./clusters). Model endpoints can [stream their answers](./run-jobs#model-endpoints).

## AI assistants

Assistants that support the Model Context Protocol (MCP), such as Claude, can use ComputeMesh directly: list machines, run a job and read the result.

In [signal-only mode](./operations#signal-only), as on computemesh.io, assistants cannot submit jobs.

Each access key has a role, so you decide what an assistant may do. See [Roles and access](./roles).
