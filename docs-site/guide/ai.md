# AI workloads and agents

## AI jobs

Run ready-made embeddings, answering prompts and speech to text, or your own container. Prompts and speech to text were tested on one card, an NVIDIA Tesla T4, under gVisor. Other graphics cards are not yet tested. See [Share your hardware](./providers#graphics-processors).

## AI agents

[Agent tasks](./agents) run your agent once or keep it always on. An agent that needs the internet runs only on your own machines, not a partner's. An agent that calls an outside model needs no graphics processor.

## AI assistants

Assistants that support the Model Context Protocol (MCP), such as Claude, can [list machines, run jobs and read results](./integrations#ai-assistants).

## Model endpoints

A [model endpoint](./run-jobs#model-endpoints) serves a model and streams its answers.

## In signal-only mode

computemesh.io runs in [signal-only mode](./operations#signal-only):

- Model endpoints are off.
- AI assistants cannot submit jobs, because their tool can only upload input.
- Every job, agents included, must name where its result goes: your storage or a link.
