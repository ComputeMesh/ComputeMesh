# CI/CD and AI assistants

![CI/CD starts a runner for each build, the command line runs jobs, and AI assistants connect over MCP.](/connect.svg)

## CI/CD

Connect a GitHub repository or a GitLab project (including a self-hosted GitLab) on the **CI/CD** page. ComputeMesh then starts a one-time runner on your machines for each waiting build. Public repositories are refused.

## Command line

The `mesh` command submits and follows jobs, and connects `kubectl` to a [rented cluster](./clusters). Model endpoints can [stream their answers](./notebooks#model-endpoints).

## AI assistants

Assistants that support the Model Context Protocol (MCP), such as Claude, can use ComputeMesh directly: list machines and jobs, see spending, run a job and read the result.

Create an access key on the **AI assistants** page. The page then shows what to copy for your assistant.

| Assistant | How it connects |
|---|---|
| Claude Code, Cursor, VS Code | To the server's `/mcp` address, with the key in the `Authorization` header. Nothing to download. |
| Claude Desktop | Through a small program on your computer (Mac or Linux). |

For Claude Code, the command on the page includes `--scope user`, so ComputeMesh is available in every folder. Without it, only the folder you ran the command in has it. To check the connection, run `claude mcp list`. To replace a key, run `claude mcp remove computemesh`, then add it again.

ChatGPT and Claude's web connectors are not supported yet.

Through `/mcp` the assistant cannot read files on your computer: job input is given as text. The downloaded program can also upload a file and save a result.

In [signal-only mode](./hosting#signal-only), as on computemesh.io, job data does not pass through the server. An assistant can still deploy a job:

1. Connect your storage on the **Storage** page.
2. Put the input file in its `assistant/` folder.
3. Ask the assistant to run a job on it.

The result is written to `computemesh-results/` in your storage. Through `/mcp` the assistant cannot read it.

### Documentation for assistants

These pages also exist as plain text, so an assistant can read them without the layout:

- [docs.computemesh.io/llms.txt](https://docs.computemesh.io/llms.txt) lists all pages, with a link to each as Markdown.
- [docs.computemesh.io/llms-full.txt](https://docs.computemesh.io/llms-full.txt) holds everything in one file.

### Choose a machine

An assistant can compare machines before it spends anything. For example: "Test all the machines I can test for free, and tell me which one gives the most speed for its price." It starts the [free tests](./run-jobs#test-a-machine-for-free) and reads the results. This needs a key that can run jobs.

### Book machines

With a Manager or Admin key, an assistant can also [book machines](./bookings), or answer offers and set prices for a provider. For example: "Book machine 12 for 30 days. Offer 50 euros. If that is refused, pay the start price, but not over 65 without asking me."

- It can list offers, make one, accept, decline and end a booking. With a Viewer or Jobs key it can only look.
- With an Admin key it can also answer requests, and [pause a company or stop sharing](./provider-offer#pause-or-stop-sharing) with it.
- The rules are the same as in the web app: an offer binds your company, and an own price can be tried once in 24 hours for each type of machine. Several machines of one type can be booked together.
- The assistant is told to ask you before it commits your company. The server cannot check that it did, so set limits in your instructions, and a [lowest price](./bookings#for-providers) as a provider.
- The history of offers shows that an access key was used.

Each access key has a role, so you decide what an assistant may do. See [Roles and access](./roles).
