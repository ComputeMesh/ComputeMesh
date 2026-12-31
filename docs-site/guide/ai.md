# AI workloads and agents

## AI jobs

Run ready-made embeddings, answering prompts and speech to text, or your own container. Prompts and speech to text were tested on two cards, an NVIDIA Tesla T4 and an NVIDIA A10G, under gVisor. Other graphics cards are not yet tested. [Run Qwen](./guide-qwen) shows how to use an open language model. See [Graphics processors](./platforms#graphics-processors).

## AI agents

[AI agents](./agents) run once or stay always on. An agent that needs the internet runs only on your own machines, not a partner's. An agent that calls an outside model needs no graphics processor.

## AI assistants

Assistants that support the Model Context Protocol (MCP), such as Claude, can [list machines, run jobs and read results](./integrations#ai-assistants).

## Model endpoints

A [model endpoint](./notebooks#model-endpoints) serves a model and streams its answers, on a self-hosted server.

## In signal-only mode

computemesh.io runs in [signal-only mode](./hosting#signal-only):

- Notebooks and model endpoints are off.
- AI assistants can run jobs, on files in the `assistant/` folder of your connected storage. They cannot send input as text or read results. See [AI assistants](./integrations#ai-assistants).
- To keep a job's result, agents included, name where it goes: your storage or a link. Without one, no result is kept.
