# Build on a Linux NVIDIA machine: docker build -t mesh.local/gpu:v1 tools/gpu
FROM pytorch/pytorch:2.6.0-cuda12.4-cudnn9-runtime@sha256:77f17f843507062875ce8be2a6f76aa6aa3df7f9ef1e31d9d7432f4b0f563dee
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg && rm -rf /var/lib/apt/lists/*
# torch stays at the base image's version: torchvision is built for exactly that one.
RUN pip install --no-cache-dir "torch==2.5.1" "torchvision==0.20.1" "transformers>=4.45,<4.50" "accelerate<1.4" \
  && python -c "from transformers import pipeline"
ENV HF_HOME=/model
RUN python -c "from huggingface_hub import snapshot_download as d; d('openai/whisper-small'); d('Qwen/Qwen2.5-0.5B-Instruct')" \
  && chmod -R a+rX /model
COPY gpu.py /gpu.py
ENV HF_HUB_OFFLINE=1 TMPDIR=/out HOME=/out NVIDIA_DRIVER_CAPABILITIES=compute,utility,video
