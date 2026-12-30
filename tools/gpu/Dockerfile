# Build on a Linux NVIDIA machine: docker build -t mesh.local/gpu:v1 tools/gpu
FROM pytorch/pytorch:2.5.1-cuda12.4-cudnn9-runtime@sha256:c8268a92a69bd500f8be0e665b2630ee006dadaf7bfbc24249141b15ff622755
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg && rm -rf /var/lib/apt/lists/*
# torch stays at the base image's version: torchvision is built for exactly that one.
RUN pip install --no-cache-dir "torch==2.5.1" "torchvision==0.20.1" "transformers>=4.45,<4.50" "accelerate<1.4" \
  && python -c "from transformers import pipeline"
ENV HF_HOME=/model
RUN python -c "from huggingface_hub import snapshot_download as d; d('openai/whisper-small'); d('Qwen/Qwen2.5-0.5B-Instruct')" \
  && chmod -R a+rX /model
COPY gpu.py /gpu.py
ENV HF_HUB_OFFLINE=1 TMPDIR=/out HOME=/out NVIDIA_DRIVER_CAPABILITIES=compute,utility,video
