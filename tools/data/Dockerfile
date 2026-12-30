# SQL on files, with DuckDB. No extension is downloaded when a job runs.
FROM python:3.12-slim@sha256:df5f432ededef71dda688441d1e57f631b2427541ac6cce5cf65da41745d3f76
RUN pip install --no-cache-dir --no-deps duckdb==2.0.1
COPY sql.py /sql.py
