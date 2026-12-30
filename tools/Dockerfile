FROM python:3.15-slim@sha256:0f67aa500f18586fe4e9bb124c4431661e28e5254fddab76027fc8b8fc751b8a
RUN apt-get update && apt-get install -y --no-install-recommends poppler-utils tesseract-ocr ffmpeg && rm -rf /var/lib/apt/lists/*
RUN pip install --no-cache-dir fastembed
RUN python -c "from fastembed import TextEmbedding; TextEmbedding('BAAI/bge-small-en-v1.5', cache_dir='/model')"
RUN chmod -R a+rX /model
COPY embed.py /embed.py
COPY tools.py /tools.py
ENV HF_HUB_OFFLINE=1 TMPDIR=/out
