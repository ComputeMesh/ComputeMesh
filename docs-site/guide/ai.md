# AI workloads and agents

![Use a model, train a model or run an agent. Agents run only on your own machines.](/ai-ways.svg)

## AI jobs

Run ready-made embeddings, answering prompts and speech to text, or your own container. Prompts and speech to text were tested on two cards, an NVIDIA Tesla T4 and an NVIDIA A10G, under gVisor. Other graphics cards are not yet tested. [Run Qwen](./guide-qwen) shows how to use an open language model. See [Graphics processors](./platforms#graphics-processors).

## Training

You can fine-tune open models such as Qwen, and train models with your own script, on GPUs that other companies are not using.

| What | How | Tested with |
|---|---|---|
| Fine-tune a model with your examples | The template [Fine-tune a model](./run-jobs#templates-for-ai-frameworks) (LoRA) | Qwen 2.5 with 1.5 billion parameters, on a Tesla T4 and an A10G |
| Train with your own script | The template **PyTorch script**, or your own container | Small models, on a Tesla T4 and an A10G |
| Train one model on several machines | [One job on several machines](./teams) | A small model on two servers with one Tesla T4 each |

What to know before you start:

- **Large language models from scratch do not fit.** They need many cards with special fast networks, which ComputeMesh does not use.
- **A model file can be up to 5 GB.** Fine-tuning models with 7 billion parameters or more is not tested.
- **Save your progress.** A provider can take a machine back after 2 minutes' notice. [Long work that survives a stop](./guide-resume) shows how.
- **The owner of the machine can technically read your model and examples.** Train on your own machine if they are confidential.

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
