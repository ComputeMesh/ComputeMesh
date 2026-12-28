FROM python:3.12-slim
RUN pip install --no-cache-dir fastembed
RUN python -c "from fastembed import TextEmbedding; TextEmbedding('BAAI/bge-small-en-v1.5', cache_dir='/model')"
RUN chmod -R a+rX /model
COPY embed.py /embed.py
ENV HF_HUB_OFFLINE=1 TMPDIR=/out
CMD ["python", "/embed.py"]
