"""Runs the SQL query in the variable SQL on /in/input and writes /out/result.

One CSV, JSON or Parquet file is the table "input". In a zip, each file is a
table with the file's name. FORMAT is csv (the default), json or parquet.
"""
import os
import re
import sys
import zipfile

import duckdb

MAX_FILES = 1000
READERS = {".csv": "read_csv", ".tsv": "read_csv", ".txt": "read_csv", ".json": "read_json",
           ".jsonl": "read_json", ".ndjson": "read_json", ".parquet": "read_parquet"}
FORMATS = {"csv": "FORMAT csv, HEADER", "json": "FORMAT json", "parquet": "FORMAT parquet"}
WORK = "/out/work"


def kind(path):
    """The reader for a file whose name says nothing."""
    with open(path, "rb") as f:
        start = f.read(4096)
    if start[:4] == b"PAR1":
        return "read_parquet"
    return "read_json" if start.removeprefix(b"\xef\xbb\xbf").lstrip()[:1] in (b"{", b"[") else "read_csv"


def tables():
    """Yields (table, reader, path). Names from the zip are never used as paths."""
    if not zipfile.is_zipfile("/in/input"):
        yield "input", kind("/in/input"), "/in/input"
        return
    used = set()
    with zipfile.ZipFile("/in/input") as z:
        names = [n for n in z.namelist() if os.path.splitext(n)[1].lower() in READERS and not n.startswith("__MACOSX")]
        if not names:
            sys.exit("the zip holds no CSV, JSON or Parquet files")
        if len(names) > MAX_FILES:
            sys.exit(f"at most {MAX_FILES} files in one job")
        for i, name in enumerate(sorted(names)):
            base, ending = os.path.splitext(os.path.basename(name))
            table = re.sub(r"\W+", "_", base).strip("_").lower() or "file"
            while table in used:
                table += "_2"
            used.add(table)
            path = f"{WORK}/{i}{ending.lower()}"
            with z.open(name) as src, open(path, "wb") as dst:
                while chunk := src.read(1 << 20):
                    dst.write(chunk)
            yield table, READERS[ending.lower()], path


def memory():
    """What the job may use, less room for Python itself."""
    for path in ("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"):
        try:
            with open(path) as f:
                limit = int(f.read())
        except (OSError, ValueError):
            continue
        if limit < 1 << 50:
            return max(limit * 6 // 10 >> 20, 128)
    return 600


def main():
    query, form = os.environ.get("SQL", "").strip(), (os.environ.get("FORMAT") or "csv").strip().lower()
    if not query:
        sys.exit("give the query in the variable SQL, for example SQL=SELECT count(*) FROM input")
    if form not in FORMATS:
        sys.exit("FORMAT must be csv, json or parquet")
    os.makedirs(WORK, exist_ok=True)
    db = duckdb.connect(config={"memory_limit": f"{memory()}MB", "temp_directory": WORK,
                                "autoinstall_known_extensions": "false", "autoload_known_extensions": "false"})
    for table, reader, path in tables():
        db.execute(f"CREATE VIEW \"{table}\" AS SELECT * FROM {reader}('{path}')")
        columns = ", ".join(f"{c[0]} {c[1]}" for c in db.execute(f'DESCRIBE "{table}"').fetchall())
        print(f"table {table}: {columns}")
    # The job's sandbox is what isolates it; this only stops slips.
    db.execute(f"SET allowed_directories = ['/in/', '{WORK}/']")
    db.execute("SET allowed_paths = ['/out/result']")
    db.execute("SET enable_external_access = false")
    db.execute("SET lock_configuration = true")
    *before, last = [s.query.strip().rstrip(";") for s in duckdb.extract_statements(query)]
    for statement in before:
        db.execute(statement)
    # The line break ends a comment on the query's last line.
    rows = db.execute(f"COPY ({last}\n) TO '/out/result' ({FORMATS[form]})").fetchone()[0]
    print(f"{rows} rows written as {form}")


if __name__ == "__main__":
    try:
        main()
    except duckdb.Error as e:
        sys.exit(f"DuckDB: {e}")
