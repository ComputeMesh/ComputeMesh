"""GPU jobs. Each reads /in/input and writes /out/result. Not yet run on a GPU."""
import json
import sys

from transformers import pipeline


def transcribe(out):
    asr = pipeline("automatic-speech-recognition", model="openai/whisper-small", device=0, chunk_length_s=30)
    out.write(asr("/in/input", return_timestamps=True)["text"].strip() + "\n")


def generate(out):
    """One prompt per line, one JSON answer per line."""
    chat = pipeline("text-generation", model="Qwen/Qwen2.5-0.5B-Instruct", device=0, torch_dtype="auto")
    for prompt in open("/in/input", encoding="utf-8-sig").read().splitlines():
        if not prompt.strip():
            continue
        reply = chat([{"role": "user", "content": prompt}], max_new_tokens=256, do_sample=False)
        answer = reply[0]["generated_text"][-1]["content"]
        out.write(json.dumps({"prompt": prompt, "answer": answer}, ensure_ascii=False) + "\n")


if __name__ == "__main__":
    with open("/out/result", "w", encoding="utf-8") as out:
        {"transcribe": transcribe, "generate": generate}[sys.argv[1]](out)
