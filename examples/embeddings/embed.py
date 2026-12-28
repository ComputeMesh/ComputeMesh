"""One text per line in /in/input, one JSON vector per line in /out/result."""
import json
import math
import time

from fastembed import TextEmbedding


def cpu_limit():
    """Threads must match the container's CPU limit, which os.cpu_count() ignores."""
    try:
        quota, period = open("/sys/fs/cgroup/cpu.max").read().split()
        return max(1, math.floor(int(quota) / int(period)))
    except (OSError, ValueError):
        return None


texts = open("/in/input").read().splitlines()
model = TextEmbedding("BAAI/bge-small-en-v1.5", cache_dir="/model",
                      local_files_only=True, threads=cpu_limit())
start = time.time()
with open("/out/result", "w") as out:
    for vector in model.embed(texts, batch_size=32):
        out.write(json.dumps(vector.tolist()) + "\n")
took = time.time() - start
print(f"{len(texts)} texts in {took:.1f}s = {len(texts) / took:.1f} texts/s, threads={cpu_limit()}")
