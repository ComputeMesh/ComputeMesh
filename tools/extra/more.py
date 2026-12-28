"""More ready-made jobs. Each reads /in/input and writes /out/result."""
import glob
import os
import re
import subprocess
import sys
import tempfile
import zipfile

sys.path.insert(0, "/")

PICTURES = (".png", ".jpg", ".jpeg", ".tif", ".tiff", ".webp")
MAX_FILES = 1000


def pictures(work):
    """Yields (name, path) for each picture in the zip. Names from the zip are
    never used as paths, so a hostile zip cannot write outside the folder."""
    with zipfile.ZipFile("/in/input") as z:
        names = [n for n in z.namelist() if n.lower().endswith(PICTURES) and not n.startswith("__MACOSX")]
        if not names:
            sys.exit("the zip holds no pictures (png, jpg, tif or webp)")
        if len(names) > MAX_FILES:
            sys.exit(f"at most {MAX_FILES} pictures in one job")
        for i, name in enumerate(sorted(names)):
            path = os.path.join(work, f"{i}{os.path.splitext(name)[1].lower()}")
            with z.open(name) as src, open(path, "wb") as dst:
                while chunk := src.read(1 << 20):
                    dst.write(chunk)
            yield name, path
            os.remove(path)


def clean(name, ending):
    base = re.sub(r"[^\w.-]+", "_", os.path.splitext(name)[0]).strip("._") or "file"
    return base + ending


def ocr_zip():
    used = set()
    with tempfile.TemporaryDirectory(dir="/out") as work, zipfile.ZipFile("/out/result", "w", zipfile.ZIP_DEFLATED) as out:
        for name, path in pictures(work):
            text = subprocess.run(["tesseract", path, "stdout"], capture_output=True)
            if text.returncode:
                print(f"could not read {name}")
                continue
            entry = clean(name, ".txt")
            while entry in used:
                entry = "_" + entry
            used.add(entry)
            out.writestr(entry, text.stdout)
        print(f"read {len(used)} pictures")


def resize_zip():
    used = set()
    with tempfile.TemporaryDirectory(dir="/out") as work, zipfile.ZipFile("/out/result", "w") as out:
        for name, path in pictures(work):
            small = os.path.join(work, "small.jpg")
            done = subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-i", path, "-vf",
                                   "scale='min(1280,iw)':'min(1280,ih)':force_original_aspect_ratio=decrease",
                                   "-frames:v", "1", small])
            if done.returncode:
                print(f"could not resize {name}")
                continue
            entry = clean(name, ".jpg")
            while entry in used:
                entry = "_" + entry
            used.add(entry)
            out.write(small, entry)
        print(f"resized {len(used)} pictures")


def pdf_pages():
    with tempfile.TemporaryDirectory(dir="/out") as work:
        subprocess.run(["pdftoppm", "-png", "-r", "110", "-l", "200", "/in/input", f"{work}/page"], check=True)
        pages = sorted(glob.glob(f"{work}/page*.png"))
        with zipfile.ZipFile("/out/result", "w") as out:
            for p in pages:
                out.write(p, os.path.basename(p))
        print(f"{len(pages)} pages")


def luhn(digits):
    total = 0
    for i, d in enumerate(reversed(digits)):
        n = int(d) * (1 + i % 2)
        total += n - 9 if n > 9 else n
    return total % 10 == 0


def card(m):
    return "[CARD]" if luhn(re.sub(r"\D", "", m.group())) else m.group()


RULES = [
    (re.compile(r"[\w.+-]+@[\w-]+(\.[\w-]+)+"), "[EMAIL]"),
    (re.compile(r"\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,3})?\b"), "[IBAN]"),
    (re.compile(r"\b\d(?:[ -]?\d){12,18}\b"), card),
    (re.compile(r"(?<![\w+])(?:\+|00|\(?0)\d(?:[ ()./-]{0,2}\d){6,13}(?!\w)"), "[PHONE]"),
]


def redact():
    changed = 0
    with open("/in/input", encoding="utf-8-sig", errors="replace") as f, open("/out/result", "w", encoding="utf-8") as out:
        for line in f:
            for pattern, mark in RULES:
                new = pattern.sub(mark, line)
                changed += new != line
                line = new
            out.write(line)
    print(f"made changes on {changed} occasions; names and addresses are not detected, so check the result")


def search():
    """First line: what you look for. Every other line: a document."""
    import json
    from tools import lines, model, vectors
    query, *texts = lines()
    if not texts:
        sys.exit("put your question on the first line, then one text per line")
    m = model()
    scores = vectors(m, texts) @ vectors(m, [query])[0]
    with open("/out/result", "w", encoding="utf-8") as out:
        for i in scores.argsort()[::-1]:
            out.write(json.dumps({"score": round(float(scores[i]), 3), "text": texts[i]}, ensure_ascii=False) + "\n")


def duplicates():
    """Groups lines that say the same thing in different words."""
    import json
    from tools import lines, model, vectors
    texts = lines()
    if not 2 <= len(texts) <= 20000:
        sys.exit("give between 2 and 20000 lines")
    v = vectors(model(), texts)
    taken, groups = set(), 0
    with open("/out/result", "w", encoding="utf-8") as out:
        for i, text in enumerate(texts):
            if i in taken:
                continue
            close = [j for j in (v[i:] @ v[i] >= 0.9).nonzero()[0] + i if j != i and j not in taken]
            if close:
                taken.update(close)
                groups += 1
                out.write(json.dumps({"text": text, "similar": [texts[j] for j in close]}, ensure_ascii=False) + "\n")
    print(f"{len(texts)} lines, {groups} groups of similar lines")


if __name__ == "__main__":
    {"ocr-zip": ocr_zip, "resize-zip": resize_zip, "pdf-pages": pdf_pages,
     "redact": redact, "search": search, "duplicates": duplicates}[sys.argv[1]]()
