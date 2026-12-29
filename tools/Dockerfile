FROM python:3.12-slim@sha256:df5f432ededef71dda688441d1e57f631b2427541ac6cce5cf65da41745d3f76
RUN apt-get update && apt-get install -y --no-install-recommends poppler-utils tesseract-ocr ffmpeg && rm -rf /var/lib/apt/lists/*
RUN pip install --no-cache-dir fastembed
RUN python -c "from fastembed import TextEmbedding; TextEmbedding('BAAI/bge-small-en-v1.5', cache_dir='/model')"
RUN chmod -R a+rX /model
COPY embed.py /embed.py
COPY tools.py /tools.py
ENV HF_HUB_OFFLINE=1 TMPDIR=/out
