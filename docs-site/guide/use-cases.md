# Who it is for

## Good fits

Work that takes an input, runs, and produces an output:

- Document processing: text extraction from PDFs, reading text in images
- Data preparation: cleaning CSV files, converting formats
- Text and AI batches: classifying, creating embeddings, comparing model outputs with small models
- Video and audio conversion, image resizing
- Searching documents, finding duplicate files, redacting text
- Interactive data work in a [notebook](/guide/run-jobs#notebooks)
- Work that should run near your users or data, or stay in the EU
- Your own scripts and container images
- CI/CD builds, on your own machines
- A temporary Kubernetes environment for testing

## Not a good fit today

- Public websites or APIs that must stay up
- Databases and other services that keep data
- Highly sensitive or regulated data on another company's machine
- Training large models

## Examples

**A photo studio** edits large batches of pictures. It runs them on a partner's powerful machine in the same city.

**A data analyst** needs more memory for an afternoon. They open a notebook on a partner's machine and close it when done.

**An accounting firm** has a monthly batch of scanned invoices. It runs them on a partner's servers instead of buying its own.

**A software company** has build servers that sit idle at night. It offers them to a partner and earns from those hours.
