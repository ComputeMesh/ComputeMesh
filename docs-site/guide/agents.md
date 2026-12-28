# Agent tasks

An AI agent usually needs to call a model service or another API. Tick **Network access** when deploying to allow that.

- It runs **only on your own machines**, and is free.
- Only a company admin (or an individual on their own account) can start one.
- Give API keys as environment variables. They are hidden in the app and erased when the job ends. Until then they are stored unencrypted, and appear in logs if your program prints them.
- The job can reach everything the machine can reach, including cloud permissions attached to a server.
- It runs for at most 24 hours and cannot receive requests.

An agent that calls an outside model does not need a graphics processor (GPU). You need one only to run a model yourself.

::: warning Not available yet
Always-on agents, and agents with internet access on a partner's machine.
:::
