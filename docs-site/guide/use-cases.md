# Use cases

ComputeMesh suits companies that need computing power from time to time, and companies that own more than they use.

![Work with a beginning and an end fits. Websites that must stay up, databases and highly sensitive data do not.](/fits.svg)

## Good fits

Work that takes an input, runs, and produces an output:

- Document processing: text extraction from PDFs, reading text in images
- Data preparation: cleaning CSV files, converting formats
- Text and AI batches: classifying, creating embeddings, comparing model outputs with small models
- Fine-tuning open models such as Qwen with your own examples, and training models with your own script. See [Training](./ai#training)
- Video and audio conversion, image resizing
- Searching documents, finding duplicate files, redacting text
- Interactive work in a [pod with SSH](./pods), or a [notebook](./notebooks) on a self-hosted server
- Work that should run near your users or data, or stay in the EU
- Your own scripts and container images
- CI/CD builds, on your own machines
- A temporary [Kubernetes cluster](./clusters) for testing, on a self-hosted server

## Not a good fit today

- Public websites or APIs that must stay up
- Databases and other services that keep data
- Highly sensitive or regulated data on another company's machine
- Training large language models from scratch, which needs many cards with special fast networks

## Example scenarios

These scenarios are illustrations, not customer references.

**A photo studio** resizes large batches of pictures. It runs the jobs on a partner's machine in the same city.

**A data analyst** needs more memory for an afternoon. They open a pod on a partner's machine and end it when done.

**An accounting firm** has a monthly batch of scanned invoices. It runs them on a partner's servers instead of buying its own.

**A machine manufacturer** wants an open language model to answer questions in the style of its public manuals. It fine-tunes the model on a partner's GPU, downloads the result and uses it on its own computers.

**A software company** has build servers that sit idle at night. It offers them to a partner and earns from those hours.
