# Build on a Linux NVIDIA machine: docker build -t mesh.local/gpu:v1 tools/gpu
FROM pytorch/pytorch:2.5.1-cuda12.4-cudnn9-runtime
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg && rm -rf /var/lib/apt/lists/*
RUN pip install --no-cache-dir "transformers>=4.45,<5" accelerate
ENV HF_HOME=/model
RUN python -c "from huggingface_hub import snapshot_download as d; d('openai/whisper-small'); d('Qwen/Qwen2.5-0.5B-Instruct')"
RUN chmod -R a+rX /model
COPY gpu.py /gpu.py
ENV HF_HUB_OFFLINE=1 TMPDIR=/out HOME=/out NVIDIA_DRIVER_CAPABILITIES=compute,utility,video
