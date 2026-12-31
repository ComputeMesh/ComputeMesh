# ComputeMesh for Haystack pipelines

A [Haystack](https://pypi.org/project/haystack-ai/) component that reads, splits and embeds your files as one job on a machine your company may use through [ComputeMesh](https://computemesh.io), instead of on your own computer.

PDF, Word, Markdown and text files go in. Haystack documents with embeddings come out, ready for any document store.

This is a community integration. Haystack is a separate open-source project, and ComputeMesh is not affiliated with it.

## Install

```sh
pip install "git+https://github.com/ComputeMesh/ComputeMesh.git#subdirectory=integrations/haystack"
pip install fastembed-haystack   # to embed questions with the same model
```

## Use

Create an access key with the role **Jobs** in ComputeMesh and put it in `MESH_API_KEY`. [Connect your storage](https://docs.computemesh.io/guide/storage) and put a zip of your files there.

```python
from haystack import Pipeline
from haystack.components.writers import DocumentWriter
from haystack.document_stores.in_memory import InMemoryDocumentStore
from haystack_integrations.components.preprocessors.computemesh import ComputeMeshDocumentPreparer

store = InMemoryDocumentStore(embedding_similarity_function="cosine")
index = Pipeline()
index.add_component("prepare", ComputeMeshDocumentPreparer())
index.add_component("write", DocumentWriter(store))
index.connect("prepare.documents", "write.documents")
index.run({"prepare": {"input_object": "documents/handbook.zip", "output_object": "results/handbook.jsonl"}})
```

On a self-hosted server that is not in signal-only mode you can send files directly, up to 100 MB together:

```python
prepare = ComputeMeshDocumentPreparer(server="https://mesh.example.com")
documents = prepare.run(sources=["handbook.pdf", "faq.docx"])["documents"]
```

Embed questions with the same model, `BAAI/bge-small-en-v1.5`. It is made for English text.

## Good to know

- **The owner of the machine can technically read your files.** For confidential ones, choose a machine of your own with `node_id`.
- The component waits for the result, up to `wait_s`. If you stop it or the time is over, the job is cancelled.
- `max_price` limits the hourly price, `country` keeps the job in one country, and `allow_standard=True` also allows partners' machines with gVisor.
- Scanned pages have no text and are skipped. The job's log names each skipped file.

[The complete guide](https://docs.computemesh.io/guide/guide-haystack)

## Tests

```sh
pip install ".[test]" && pytest
```
