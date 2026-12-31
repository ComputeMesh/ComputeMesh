# Run Qwen, an open language model

Open models can be downloaded and run on a machine you choose. No outside model service sees your prompts. This guide uses Qwen, and the same steps work for other models that vLLM supports.

![The quick way uses a model that is already inside the job. The other way uses a model you bring.](/qwen.svg)

## The quick way

The ready-made job **Answer prompts** has Qwen 2.5 with 0.5 billion parameters inside. You bring only a text file.

1. Write one prompt per line in a `.txt` file.
2. Open **Deploy**, choose **Ask a language model**, then **Answer prompts**.
3. Choose your file and a machine with an NVIDIA card, and deploy.

The result has one JSON line for each prompt, with its answer. This model is very small: use it to see how everything works, or for simple tasks. Check its answers.

## With a larger model

**Prompts with vLLM** runs a model you bring. It was tested with `Qwen/Qwen2.5-1.5B-Instruct`, about 3 GB, on two cards: an NVIDIA Tesla T4 and an A10G. The T4 answered 4,000 short prompts in about 5 minutes, with the start of the program.

**1. Download and pack the model** on your own computer:

```sh
pip install huggingface_hub
hf download Qwen/Qwen2.5-1.5B-Instruct --local-dir my-model
rm -rf my-model/.cache
tar -cf my-model.tar -C my-model .
```

**2. Put `my-model.tar` in your [connected storage](./storage).** A job has no network, so it cannot download the model itself.

**3. Write the prompts**, one request per line, as `prompts.jsonl`:

```json
{"custom_id": "1", "method": "POST", "url": "/v1/chat/completions", "body": {"model": "my-model", "messages": [{"role": "user", "content": "Summarise in one sentence: ..."}], "max_tokens": 200}}
```

**4. Deploy.** Choose **Ask a language model**, **Prompts with vLLM**, your prompts, and `my-model.tar` under **Model file**.

The result has one line per request, with the same `custom_id`. The first run on a machine also downloads the image, about 10 GB, and that counts towards the time limit.

## Which model fits

- A model file can be up to 5 GB. That is enough for about 2 billion parameters in 16 bits, or for a larger model that is already quantised to 4 bits. Quantised models are not tested yet.
- The card needs memory for the model and some more for the work. The template asks for at least 12 GB of main memory for the job.
- Read the model's licence first. It differs between models, also between sizes of the same family. `Qwen2.5-0.5B-Instruct` and `Qwen2.5-1.5B-Instruct` are under Apache 2.0.

## Train it with your own examples

**Fine-tune a model** takes the same `my-model.tar` and a file with examples, and returns a small adapter. See [Templates for AI frameworks](./run-jobs#templates-for-ai-frameworks).

## Chat with it

These jobs answer a file of prompts and then end. To talk to a model while it runs, a self-hosted server offers [model endpoints](./notebooks#model-endpoints). They are off on computemesh.io, because the answers would pass through the server.

The owner of the machine can technically read your prompts and answers. Use your own machine for confidential data.
