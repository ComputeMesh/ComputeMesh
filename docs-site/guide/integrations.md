# CI/CD and AI assistants

## CI/CD

Connect a GitHub repository or a GitLab project (including a self-hosted GitLab) on the **CI/CD** page. ComputeMesh then starts a one-time runner on your machines for each waiting build. Public repositories are refused.

## Command line

The `mesh` command submits and follows jobs, and connects `kubectl` to a [rented cluster](./clusters). Model endpoints can [stream their answers](./run-jobs#model-endpoints).

## AI assistants

Assistants that support the Model Context Protocol (MCP), such as Claude, can use ComputeMesh directly: list machines and jobs, see spending, run a job and read the result.

Create an access key on the **AI assistants** page. The page then shows what to copy for your assistant.

| Assistant | How it connects |
|---|---|
| Claude Code, Cursor, VS Code | To the server's `/mcp` address, with the key in the `Authorization` header. Nothing to download. |
| Claude Desktop | Through a small program on your computer (Mac or Linux). |

ChatGPT and Claude's web connectors are not supported yet.

Through `/mcp` the assistant cannot read files on your computer: job input is given as text. The downloaded program can also upload a file and save a result.

In [signal-only mode](./operations#signal-only), as on computemesh.io, assistants cannot submit jobs, and through `/mcp` they cannot read results either.

Each access key has a role, so you decide what an assistant may do. See [Roles and access](./roles).
