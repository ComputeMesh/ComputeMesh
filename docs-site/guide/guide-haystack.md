# Prepare documents for Haystack

[Haystack](https://pypi.org/project/haystack-ai/) is an open-source framework for AI search and assistants over your own documents. Before it can answer, all documents have to be read, split into passages and turned into embeddings. For many documents that takes long. This job does it on another machine.

![Files in a zip go to a machine that reads, splits and embeds them. The result is loaded into your document store, and your own pipeline answers questions.](/haystack.svg)

**You need:** [connected storage](./storage), and a machine with the ready-made tasks. No graphics card.

## 1. Pack the documents

Put PDF, Word (`.docx`), Markdown and text files in one zip, and the zip in your storage. Folders inside the zip are fine. A single file works too.

## 2. Run the job

1. Choose **Deploy job**, **Read documents**, then **Prepare documents for Haystack**.
2. Pick the zip as the input. The suggested 2 GB of memory is enough for most documents.
3. Choose **Deploy job**.

To change the passages, set these under **Environment variables**:

| Variable | Meaning | Default |
|---|---|---|
| `WORDS` | Words in one passage | 200 |
| `OVERLAP` | Words that two passages share | 20 |

## 3. Load the result

The result has one Haystack document per line, with its text, embedding, file name and page. Load it into any Haystack document store, and embed questions with the same model:

```sh
pip install haystack-ai fastembed-haystack
```

```python
import json
from haystack import Document, Pipeline
from haystack.components.retrievers.in_memory import InMemoryEmbeddingRetriever
from haystack.document_stores.in_memory import InMemoryDocumentStore
from haystack_integrations.components.embedders.fastembed import FastembedTextEmbedder

store = InMemoryDocumentStore(embedding_similarity_function="cosine")
with open("result.jsonl", encoding="utf-8") as lines:
    store.write_documents([Document.from_dict(json.loads(line)) for line in lines])

search = Pipeline()
search.add_component("question", FastembedTextEmbedder(model="BAAI/bge-small-en-v1.5"))
search.add_component("find", InMemoryEmbeddingRetriever(store, top_k=3))
search.connect("question.embedding", "find.query_embedding")

found = search.run({"question": {"text": "How long is the warranty?"}})
for document in found["find"]["documents"]:
    print(document.meta["file_path"], document.content[:100])
```

This part runs on your own computer or server, where it can stay up.

## From a Haystack pipeline

A small component starts the job, waits for it and hands over the documents. Create an [access key](./roles#access-keys-for-programs) with the role **Jobs** and put it in `MESH_API_KEY`.

```sh
pip install "git+https://github.com/ComputeMesh/ComputeMesh.git#subdirectory=integrations/haystack"
```

```python
from haystack_integrations.components.preprocessors.computemesh import ComputeMeshDocumentPreparer

prepare = ComputeMeshDocumentPreparer()  # server="https://..." for your own server
result = prepare.run(input_object="documents/handbook.zip", output_object="results/handbook.jsonl")
store.write_documents(result["documents"])
```

- In a pipeline, connect its `documents` to a `DocumentWriter`.
- On a self-hosted server that is not in signal-only mode, `sources=["handbook.pdf"]` sends files directly, up to 100 MB together.
- If you stop it, or `wait_s` is over, the job is cancelled.

## Good to know

- **The owner of the machine can technically read your documents.** Use your own machine for confidential ones. See [Data protection](./data-protection).
- **Scans have no text**, so they are skipped. [Read them](./run-jobs) with **Read many images** first. The job's log names every skipped file.
- **The model is made for English.** It is `BAAI/bge-small-en-v1.5`. For other languages, build your own image from [this one](https://github.com/ComputeMesh/ComputeMesh/tree/main/tools/haystack) with another model.
- **Measured:** 49 files with 187 passages took 35 seconds on 2 processor cores of an ordinary computer. More cores are faster. It was not tested on a graphics card.
- This is a community integration. Haystack is a separate open-source project, and ComputeMesh is not affiliated with it.
