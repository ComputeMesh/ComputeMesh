# Documents for Haystack (Apache-2.0), on top of the tools
# image, which holds the embedding model. Nothing is downloaded when a job runs.
FROM mesh.local/tools:v2
RUN pip install --no-cache-dir haystack-ai==3.6.0 fastembed-haystack==3.0.1 pypdf==7.4.2 python-docx==1.2.0
COPY index.py /index.py
ENV HAYSTACK_TELEMETRY_ENABLED=False
