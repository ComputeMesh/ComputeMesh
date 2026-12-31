# AI agents

An AI agent usually needs to call a model service or another API. In **Deploy job**, choose **Run an AI agent**: it switches on **Network access** and **Always on** for you. You can untick both under **More options**.

![An agent on your own machine calls a model service or other systems. With Always on, it starts again when it ends.](/ai-agent.svg)

- It runs **only on your own machines**, and is free.
- Only a company admin (or an individual on their own account) can start one.
- Give API keys as environment variables. They are hidden in the app and erased when the job ends. Until then they are stored encrypted. They appear in logs if your program prints them.
- The job can reach everything the machine can reach, including cloud permissions attached to a server.
- A run lasts at most 24 hours, and it cannot receive requests.

## Always on

Tick **Always on** to keep an agent running. Whenever a run ends, for any reason, it starts again, until you cancel the job.

- A program that keeps stopping is restarted less often, up to every 5 minutes.
- Each restart is a fresh environment: nothing it saved is kept.
- Logs and results show the last finished run.
- It cannot use files from connected storage.
- Environment variables stay stored until you cancel the job.

An agent that calls an outside model does not need a graphics processor (GPU). You need one only to run a model yourself.

::: warning Not available yet
Agents with network access on a partner's machine.
:::
