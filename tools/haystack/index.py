"""Prepares documents for Haystack: a zip of files, or one file, in /in/input.
Writes one Haystack document per line, with its embedding, to /out/result."""
import json
import logging
import os
import sys
import time
import zipfile

from haystack.components.converters import DOCXToDocument, PyPDFToDocument, TextFileToDocument
from haystack.components.preprocessors import DocumentCleaner, DocumentSplitter
from haystack.dataclasses import ByteStream
from haystack_integrations.components.embedders.fastembed import FastembedDocumentEmbedder

MODEL = "BAAI/bge-small-en-v1.5"
KINDS = {".pdf": PyPDFToDocument, ".docx": DOCXToDocument, ".txt": TextFileToDocument, ".md": TextFileToDocument}
BATCH = 256  # passages held in memory at once


def cpu_limit():
    """Threads must match the container's CPU limit, which os.cpu_count() ignores."""
    try:
        quota, period = open("/sys/fs/cgroup/cpu.max").read().split()
        return max(1, int(quota) // int(period))
    except (OSError, ValueError):
        return None


def files():
    """Yields (name, content). A Word file is a zip too, so look inside."""
    if not zipfile.is_zipfile("/in/input"):
        data = open("/in/input", "rb").read()
        yield "document.pdf" if data.startswith(b"%PDF") else "document.txt", data
        return
    with zipfile.ZipFile("/in/input") as z:
        if "word/document.xml" in z.namelist():
            yield "document.docx", open("/in/input", "rb").read()
            return
        for f in z.infolist():
            hidden = any(part.startswith((".", "__MACOSX")) for part in f.filename.split("/"))
            if not f.is_dir() and not hidden:
                yield f.filename, z.read(f)


def number(name, default):
    value = os.environ.get(name, "").strip() or default
    try:
        return int(value)
    except ValueError:
        sys.exit(f"{name} must be a number, not {value!r}")


def main():
    logging.getLogger("haystack").setLevel(logging.ERROR)  # a file that fails is named below
    words, overlap = number("WORDS", 200), number("OVERLAP", 20)
    if not 0 <= overlap < words:
        sys.exit("OVERLAP must be smaller than WORDS")
    clean, split = DocumentCleaner(), DocumentSplitter(split_by="word", split_length=words, split_overlap=overlap)
    embed = FastembedDocumentEmbedder(model=MODEL, cache_dir="/model", threads=cpu_limit(), local_files_only=True, progress_bar=False)
    for part in (clean, split, embed):
        if hasattr(part, "warm_up"):
            part.warm_up()
    converters, waiting, read, passages, skipped, start = {}, [], 0, 0, [], time.time()

    with open("/out/result", "w", encoding="utf-8") as out:
        def flush():
            for doc in embed.run(documents=waiting)["documents"]:
                out.write(json.dumps(doc.to_dict(flatten=False), ensure_ascii=False) + "\n")
            waiting.clear()

        for name, data in files():
            kind = os.path.splitext(name)[1].lower()
            if kind not in KINDS:
                skipped.append(f"{name}: this kind of file is not supported")
                continue
            convert = converters.setdefault(kind, KINDS[kind]())
            try:
                docs = convert.run(sources=[ByteStream(data=data)], meta=[{"file_path": name}])["documents"]
                docs = split.run(documents=clean.run(documents=docs)["documents"])["documents"]
            except Exception as e:  # one damaged file must not lose the others
                skipped.append(f"{name}: {e}")
                continue
            docs = [d for d in docs if (d.content or "").strip()]
            if not docs:
                skipped.append(f"{name}: no text found, it may be a scan or damaged")
                continue
            read += 1
            for doc in docs:
                waiting.append(doc)
                passages += 1
                if len(waiting) == BATCH:
                    flush()
        if waiting:
            flush()
    for line in skipped:
        print("skipped", line)
    if not read:
        sys.exit("no document could be read")
    took = time.time() - start
    print(f"{read} files, {passages} passages in {took:.1f}s = {passages / took:.1f} passages/s, {len(skipped)} skipped, model {MODEL}")


if __name__ == "__main__":
    main()
