"""Ready-made jobs. Each reads /in/input and writes /out/result."""
import csv
import json
import sys


def lines():
    return [l for l in open("/in/input", encoding="utf-8-sig").read().splitlines() if l.strip()]


def model():
    from fastembed import TextEmbedding
    return TextEmbedding("BAAI/bge-small-en-v1.5", cache_dir="/model", local_files_only=True, threads=1)


def vectors(m, texts):
    import numpy as np
    v = np.array(list(m.embed(texts, batch_size=32)))
    return v / np.linalg.norm(v, axis=1, keepdims=True)


def csv2jsonl(out):
    """Trims whitespace and drops empty and duplicate rows."""
    seen = set()
    with open("/in/input", newline="", encoding="utf-8-sig") as f:
        for row in csv.DictReader(f):
            row = {(k or "extra").strip(): v.strip() if isinstance(v, str) else v for k, v in row.items()}
            line = json.dumps(row, ensure_ascii=False)
            if any(row.values()) and line not in seen:
                seen.add(line)
                out.write(line + "\n")


def classify(out):
    """First line: labels separated by commas. Every other line: a text."""
    first, *texts = lines()
    labels = [l.strip() for l in first.split(",") if l.strip()]
    if len(labels) < 2 or not texts:
        sys.exit("need two or more labels on the first line, then one text per line")
    m = model()
    scores = vectors(m, texts) @ vectors(m, labels).T
    for text, s in zip(texts, scores):
        best = int(s.argmax())
        out.write(json.dumps({"text": text, "label": labels[best], "similarity": round(float(s[best]), 3)}) + "\n")


def evaluate(out):
    """JSON Lines with "expected" and "actual". Compares meaning, not correctness."""
    rows = [json.loads(l) for l in lines()]
    m = model()
    a = vectors(m, [str(r["expected"]) for r in rows])
    b = vectors(m, [str(r["actual"]) for r in rows])
    total, exact = 0.0, 0
    for row, x, y in zip(rows, a, b):
        same = str(row["expected"]).strip() == str(row["actual"]).strip()
        score = float(x @ y)
        total, exact = total + score, exact + same
        out.write(json.dumps({**row, "exact": same, "similarity": round(score, 3)}) + "\n")
    print(f"{len(rows)} rows, exact {exact}, mean similarity {total / len(rows):.3f}")


if __name__ == "__main__":
    with open("/out/result", "w", encoding="utf-8") as out:
        {"csv2jsonl": csv2jsonl, "classify": classify, "evaluate": evaluate}[sys.argv[1]](out)
