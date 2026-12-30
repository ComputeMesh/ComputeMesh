---
aside: false
pageClass: wide-page
---

# Notebooks and model endpoints

::: info Self-hosted servers only
Both send live traffic through the ComputeMesh server, so they are off in [signal-only mode](./hosting#signal-only) and on computemesh.io. There, use a [pod with SSH](./pods) for interactive work.
:::

## Notebooks

Choose **Notebook** when you deploy. When the job is running, choose **Open notebook** to use JupyterLab in your browser. It includes NumPy, pandas and Matplotlib.

![The server checks each session and relays it over a connection that the agent opened.](/arch-session.svg)

- The notebook has no internet access.
- Files are deleted when the job ends. Download what you want to keep first.
- You are charged while it runs. Cancel the job when you have finished.

## Model endpoints

To keep a model running and send it requests, choose **Run my own code**, **Custom container**, enter a model server image pinned by digest, and set the **port** it listens on. The image must contain `curl`.

Requests go to `/v1/endpoints/<job number>/...` with an access key that has the **Jobs** role:

```sh
curl -H "Authorization: Bearer $KEY" https://your-server/v1/endpoints/42/v1/chat/completions \
  -d '{"messages":[{"role":"user","content":"Hello"}]}'
```

- The endpoint runs until its time limit (24 hours at most) or until you cancel it, and is billed for that time.
- The model server has no network. ComputeMesh passes requests to it through the machine's agent.
- Requests up to 1 MB. An ordinary answer is up to 4 MB and arrives whole, within 2 minutes.
- Send `"stream": true` to receive the answer as the model writes it (server-sent events), for up to 10 minutes and 32 MB. Older agents answer all at once until they update.
- Suited to light use: on virtual machines, each request adds some delay.
- It does not move to another machine without restarting, and has no load balancing.
