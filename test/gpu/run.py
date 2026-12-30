"""Runs real jobs on a machine with an NVIDIA card and checks what comes back.

Prepare a temporary machine with setup.sh first. Then:
  python3 test/gpu/run.py                 every test
  python3 test/gpu/run.py vllm finetune   only these
  python3 test/gpu/run.py -price 1.10     also the cost per million tokens at that price an hour
The templates are read from the web app, so what customers get is what is tested.
A report is written to ~/gpu-test/report.json.
"""
import argparse
import csv
import io
import json
import os
import re
import subprocess
import sys
import tarfile
import time
import urllib.error
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
WORK = os.path.expanduser("~/gpu-test")
BUCKET = os.path.join(WORK, "bucket")
SERVER = os.environ.get("MESH_SERVER", "http://127.0.0.1:8080")
MODEL = "Qwen/Qwen2.5-1.5B-Instruct"  # Apache 2.0, 3 GB: fits the 5 GB limit of a model file
report, tests = {"tests": {}}, {}


def call(method, path, body=None, key=None):
    req = urllib.request.Request(SERVER + path, method=method, data=None if body is None else json.dumps(body).encode(),
                                 headers={"Authorization": "Bearer " + (key or open(WORK + "/key").read()), "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=60) as res:
            data = res.read()
    except urllib.error.HTTPError as e:
        raise AssertionError(f"{method} {path}: {e.code} {e.read().decode(errors='replace').strip()}") from None
    return json.loads(data) if data.strip()[:1] in (b"{", b"[") else data.decode(errors="replace")


def recipes():
    """The templates for AI frameworks, out of app.js."""
    js = open(os.path.join(HERE, "../../internal/web/static/app.js"), encoding="utf-8").read()
    text = {n: re.search(rf"\b{n} = '([^']*)'", js)[1] for n in ("unpackModel", "tidy")}
    work = re.findall(r'"([^"]*)"', re.search(r"const work = \[(.*?)\]", js)[1])
    out = {}
    for name in ("gpu-pytorch", "gpu-vllm", "gpu-finetune"):
        part = js[js.index(f'"{name}": {{ title:'):]
        part = part[:part.index("help:")]
        cut = re.search(r",\s+env: ", part).start()
        code, rest = part[part.index("command: ") + 9:cut], part[cut:]
        command = "".join(m[1] if m[0].startswith("'") else text[m[0]] for m in re.finditer(r"'([^']*)'|\bunpackModel\b|\btidy\b", code))
        env = re.search(r"env: (work|\[(.*?)\])", rest)
        out[name] = {"image": re.search(r'image: "([^"]*)"', part)[1], "command": ["sh", "-c", command],
                     "env": work + re.findall(r'"([^"]*)"', env[2] or ""),
                     "size": [int(n) for n in re.search(r"size: \[([^\]]*)\]", rest)[1].split(",")]}
    return out


def put(name, data):
    path = os.path.join(BUCKET, name)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "wb") as f:
        f.write(data if isinstance(data, bytes) else data.encode())
    return name


def machine(cluster=False):
    return next(n for n in call("GET", "/v1/nodes") if n["online"] and (n["owner"] == "kubernetes-cluster") == cluster)


def run(name, spec, given=None, wait=3600, ok=True, key=None):
    """Runs one job on a file in the test storage and returns its result."""
    result = f"computemesh-results/{name}/{int(time.time())}"
    m = machine()
    job = {"name": name, "cpu": 2, "mem_mb": 1024, "disk_mb": 4096, "timeout_s": 1800, "arch": m["arch"], "node_id": m["id"], "keep_logs": True, "output_object": result, **spec}
    if given is not None:
        job["input_object"] = put(f"in/{name}", given)
    began = time.time()
    made = call("POST", "/v1/jobs", job, key)
    while True:
        j = call("GET", f"/v1/jobs/{made['id']}", key=key)
        if j["state"] in ("succeeded", "failed", "cancelled") or time.time() - began > wait:
            break
        time.sleep(2)
    logs = str(call("GET", f"/v1/jobs/{made['id']}/logs", key=key))
    print(f"   job {made['id']} {j['state']} after {time.time() - began:.0f} s")
    assert (j["state"] == "succeeded") == ok, f"{j['state']}: {logs[-1500:]}"
    path = os.path.join(BUCKET, result)
    return (open(path, "rb").read() if os.path.exists(path) else b""), logs, time.time() - began


def sized(recipe):
    """The template's own size, or what the machine offers if that is less."""
    cpu, mem, disk, timeout = recipe["size"]
    m = machine()
    if cpu > m["cpu"] or mem > m["mem_mb"]:
        print(f"   the template asks for {cpu} CPU and {mem} MB; this machine offers {m['cpu']} and {m['mem_mb']}")
    return {"image": recipe["image"], "command": recipe["command"], "env": recipe["env"], "gpus": 1, "timeout_s": timeout,
            "cpu": min(cpu, m["cpu"]), "mem_mb": min(mem, m["mem_mb"]), "disk_mb": min(disk, m["disk_mb"])}


def model():
    """Downloads the test model once and packs it the way the app tells people to."""
    path = os.path.join(BUCKET, "models/my-model.tar")
    if not os.path.exists(path):
        venv = WORK + "/venv"
        subprocess.run([sys.executable, "-m", "venv", venv], check=True)
        subprocess.run([venv + "/bin/pip", "install", "-q", "huggingface_hub"], check=True)
        subprocess.run([venv + "/bin/hf", "download", MODEL, "--local-dir", WORK + "/my-model"], check=True, stdout=subprocess.DEVNULL)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        subprocess.run(["tar", "--exclude=.cache", "-cf", path + ".part", "-C", WORK + "/my-model", "."], check=True)
        os.replace(path + ".part", path)
    return "models/my-model.tar"


def test(f):
    tests[f.__name__] = f
    return f


@test
def card():
    """The agent sees the card, and its own test job used it."""
    m = machine()
    assert m["gpus"] > 0, "the machine offers no GPU"
    until = time.time() + 900
    while not m.get("check") and time.time() < until:
        time.sleep(5)
        m = machine()
    assert m["check"]["ok"], m["check"]
    assert m["check"]["gpu"], "the test job did not see the card"
    return {"model": m["gpu_model"], "memory_mb": m["gpu_mem_mb"], "isolated": m["isolated"], "gvisor": m["sandboxed"], "check": m["check"]}


@test
def ready_made():
    """Ready-made tasks that need no card."""
    out, _, _ = run("python", {"type": "python"}, "print(6 * 7)")
    assert out.strip() == b"42", out
    out, _, _ = run("sql", {"type": "sql", "env": ["SQL=SELECT city, sum(n) AS n FROM input GROUP BY city ORDER BY city", "FORMAT=csv"]}, "city,n\nBonn,1\nUlm,5\nBonn,2\n")
    assert list(csv.reader(io.StringIO(out.decode()))) == [["city", "n"], ["Bonn", "3"], ["Ulm", "5"]], out
    out, _, _ = run("classify", {"type": "classify"}, "invoice, complaint\nPlease pay 300 euros by Friday\nThe parcel arrived broken and I am angry\n")
    assert b"invoice" in out and b"complaint" in out, out
    out, _, _ = run("embeddings", {"type": "embeddings"}, "a cat\na dog\n")
    assert len(out.splitlines()) == 2, out[:200]
    out, _, _ = run("redact", {"type": "redact"}, "write to ann@example.com\n")
    assert b"ann@example.com" not in out and out, out


@test
def generate():
    out, _, s = run("gpu-generate", {"type": "gpu-generate", "gpus": 1, "mem_mb": 8192}, "What is the capital of France? Answer in one word.\n")
    assert "Paris" in json.loads(out)["answer"], out
    return {"seconds": round(s)}


@test
def speech():
    wav = subprocess.run(["espeak-ng", "-s", "140", "--stdout", "The meeting starts on Monday at nine."], check=True, capture_output=True).stdout
    out, _, s = run("gpu-speech", {"type": "gpu-speech-to-text", "gpus": 1, "mem_mb": 8192}, wav)
    assert b"monday" in out.lower(), out
    return {"seconds": round(s), "heard": out.decode().strip()}


@test
def video():
    path = WORK + "/in.mp4"
    subprocess.run(["ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=1920x1080:rate=30:duration=20", "-f", "lavfi", "-i", "sine=duration=20", "-pix_fmt", "yuv420p", path], check=True)
    out, _, s = run("gpu-video", {"type": "gpu-video-720p", "gpus": 1, "mem_mb": 4096}, open(path, "rb").read())
    open(WORK + "/out.mp4", "wb").write(out)
    height = subprocess.run(["ffprobe", "-loglevel", "error", "-select_streams", "v", "-show_entries", "stream=height", "-of", "csv=p=0", WORK + "/out.mp4"], check=True, capture_output=True, text=True).stdout.strip()
    assert height == "720", height
    return {"seconds": round(s)}


SCRIPT = """
import time, torch
assert torch.cuda.is_available(), "no card"
a = torch.randn(6000, 6000, device="cuda")
for _ in range(3): a @ a
torch.cuda.synchronize(); t = time.time()
for _ in range(20): b = a @ a
torch.cuda.synchronize()
print(torch.cuda.get_device_name(0), round(20 * 2 * 6000**3 / (time.time() - t) / 1e12, 2), "TFLOPS")
"""


@test
def pytorch():
    out, _, s = run("gpu-pytorch", sized(recipes()["gpu-pytorch"]), SCRIPT)
    assert b"TFLOPS" in out, out
    return {"seconds": round(s), "result": out.decode().strip()}


@test
def vllm():
    """Answers, then speed with many prompts at once."""
    def ask(i, text, most):
        return json.dumps({"custom_id": str(i), "method": "POST", "url": "/v1/chat/completions",
                           "body": {"model": "my-model", "max_tokens": most, "temperature": 0, "messages": [{"role": "user", "content": text}]}})
    recipe = {**sized(recipes()["gpu-vllm"]), "model_object": model(), "keep_model": True}
    out, _, first = run("gpu-vllm", recipe, ask(0, "What is the capital of France? Answer in one word.", 10) + "\n")
    assert "Paris" in json.loads(out)["response"]["body"]["choices"][0]["message"]["content"], out[:500]
    many = 4000
    topics = ["the sea", "old maps", "bread", "trains", "winter", "glass", "bees", "bridges"]
    out, logs, s = run("gpu-vllm-many", recipe, "\n".join(ask(i, f"Write a short text number {i} about {topics[i % 8]}.", 256) for i in range(many)) + "\n")
    usage = [json.loads(line)["response"]["body"]["usage"] for line in out.splitlines()]
    assert len(usage) == many, len(usage)
    read, written = sum(u["prompt_tokens"] for u in usage), sum(u["completion_tokens"] for u in usage)
    # The job's whole time, starting the program and loading the model included.
    return {"model": MODEL, "first_job_seconds": round(first), "prompts": many, "seconds": round(s), "tokens_read": read, "tokens_written": written,
            "written_per_second": round(written / s), **({"cost_per_million_written": round(report["price"] / 3600 * s / written * 1e6, 3)} if report["price"] else {})}


@test
def finetune():
    lines = [json.dumps({"messages": [{"role": "user", "content": f"What is item {i}?"}, {"role": "assistant", "content": f"Item {i} is a blue box."}]}) for i in range(40)]
    out, _, s = run("gpu-finetune", {**sized(recipes()["gpu-finetune"]), "model_object": model(), "keep_model": True}, "\n".join(lines) + "\n")
    names = tarfile.open(fileobj=io.BytesIO(out)).getnames()
    assert any(n.endswith("adapter_model.safetensors") for n in names), names
    return {"seconds": round(s), "examples": len(lines), "result_mb": round(len(out) / 1e6, 1)}


@test
def folder():
    """A folder as a job group, with one file that fails."""
    for i in range(4):
        put(f"group-in/{i}.py", f"print({i} * 10)" if i != 2 else "raise SystemExit(3)")
    m, out = machine(), f"group-out/{int(time.time())}"
    made = call("POST", "/v1/jobs", {"type": "python", "name": "group", "cpu": 1, "mem_mb": 1024, "disk_mb": 1024, "timeout_s": 300, "arch": m["arch"], "input_folder": "group-in", "output_folder": out})
    assert made["parts"] == 4, made
    until = time.time() + 600
    while time.time() < until:
        states = [p["state"] for p in call("GET", f"/v1/jobs/{made['id']}")["parts"]]
        if not {"pending", "assigned", "running"} & set(states):
            break
        time.sleep(2)
    assert sorted(states) == ["failed", "succeeded", "succeeded", "succeeded"], states
    assert open(f"{BUCKET}/{out}/3.py.result").read().strip() == "30"


@test
def limits():
    """What a job must not get."""
    out, _, _ = run("no-card", {"type": "python"}, "import os; print([f for f in os.listdir('/dev') if 'nvidia' in f])")
    assert out.strip() == b"[]", f"a job that asked for no card sees {out}"
    out, _, _ = run("no-network", {"type": "python"}, "import socket\ntry:\n    socket.create_connection(('1.1.1.1', 53), 5); print('open')\nexcept OSError: print('closed')")
    assert out.strip() == b"closed", out
    out, _, _ = run("metadata", {"type": "python"}, "import socket\ntry:\n    socket.create_connection(('169.254.169.254', 80), 5); print('open')\nexcept OSError: print('closed')")
    assert out.strip() == b"closed", out
    m = machine()
    try:
        made = call("POST", "/v1/jobs", {"type": "gpu-generate", "gpus": 1, "gpu_mem_mb": m["gpu_mem_mb"] + 1000, "cpu": 1, "mem_mb": 8192, "disk_mb": 1024, "timeout_s": 60, "arch": m["arch"], "input_object": put("in/big", "x")})
    except AssertionError:
        return
    time.sleep(25)
    j = call("GET", f"/v1/jobs/{made['id']}")
    call("POST", f"/v1/jobs/{made['id']}/cancel")
    assert j["state"] == "pending", "a job that needs a bigger card was started"


# Leaves a mark in every place a job can write to, the card's memory included.
LEAVE = """
import os, torch
mark = b"%s"
for d in ("/out", "/tmp", "/dev/shm", "/var/tmp", "/root", "/in", "/run"):
    try:
        open(d + "/mark", "wb").write(mark); print("left in", d)
    except OSError: pass
os.makedirs("/out/work", exist_ok=True); open("/out/work/big", "wb").write(mark * 200000)
os.chmod("/out/work/big", 0); os.chmod("/out/work", 0)  # locked: the agent cannot delete these alone
kept = bytearray(mark * 4000000)
free = torch.cuda.mem_get_info()[0]
card = torch.full((int(free * 0.9) // 8,), 0x5AC3E1977A6B4D2F, dtype=torch.int64, device="cuda")
torch.cuda.synchronize()
print("card filled:", card.numel() * 8 // 2**20, "MB")
"""

# Looks for it as the next customer.
LOOK = """
import mmap, os, torch
mark = bytes.fromhex("%s")
found = []
for d in ("/out", "/tmp", "/dev/shm", "/var/tmp", "/root", "/in", "/run", "/model", "/data"):
    for folder, _, names in os.walk(d):
        for n in names:
            try:
                if n in ("mark", "big") or mark in open(os.path.join(folder, n), "rb").read(1 << 26): found.append(os.path.join(folder, n))
            except OSError: pass
memory = mmap.mmap(-1, 2 << 30)  # fresh pages, straight from the system
if any(memory[i:i + (1 << 26)].strip(bytes(1)) for i in range(0, 2 << 30, 1 << 26)): found.append("memory")
free, seen, old, other = torch.cuda.mem_get_info()[0], 0, 0, 0
blocks = []
while seen < free * 0.9:
    b = torch.empty((256 << 20) // 8, dtype=torch.int64, device="cuda"); blocks.append(b)  # not cleared
    old += int((b == 0x5AC3E1977A6B4D2F).sum()); other += int((b != 0).sum()); seen += 256 << 20
if old: found.append("card memory")
print("searched on the card:", seen >> 20, "MB, not zero:", other)
print("FOUND:", found)
"""


@test
def leftovers():
    """Two customers one after the other: nothing of the first is left for the second."""
    m, stamp, mark = machine(), str(int(time.time())), "customer-a-" + os.urandom(12).hex()
    call("POST", f"/v1/nodes/{m['id']}/access", {"private": False})
    keys = []
    for who in ("customer-a-", "customer-b-"):
        keys.append(call("POST", "/v1/accounts", {"name": who + stamp})["key"])
        call("POST", "/v1/storage", {"endpoint": open(WORK + "/endpoint").read(), "bucket": "bucket", "access_key": "test", "secret_key": "test-secret-key"}, keys[-1])
    size = {**sized(recipes()["gpu-pytorch"]), "allow_standard": True, "interruptible": True}
    before = subprocess.run(["docker", "volume", "ls", "-q"], check=True, capture_output=True, text=True).stdout.split()
    left, _, _ = run("customer-a", {**size, "model_object": model()}, LEAVE % mark, key=keys[0])
    assert b"card filled" in left, left
    # On the machine itself, as its owner sees it. The bucket is A's own storage.
    scratch = subprocess.run(["sudo", "find", os.path.expanduser("~/.computemesh/scratch"), "-mindepth", "1"], check=True, capture_output=True, text=True).stdout.split()
    assert not scratch, f"left in the work folder: {scratch}"
    names = subprocess.run(["docker", "ps", "-a", "--format", "{{.Names}} {{.Image}}"], check=True, capture_output=True, text=True).stdout.splitlines()
    mine = [n for n in names if "pytorch" in n or n.startswith("mesh-")]
    assert not mine, f"containers left: {mine}"
    after = subprocess.run(["docker", "volume", "ls", "-q"], check=True, capture_output=True, text=True).stdout.split()
    assert set(after) <= set(before), f"volumes left: {set(after) - set(before)}"
    # Every file on the disk that was written since, wherever it is.
    # The mark is given in a file, as Linux logs what sudo is asked to do.
    pattern = os.path.join(BUCKET, put("mark", mark))
    hits = subprocess.run(["sudo", "find", "/", "-xdev", "-path", BUCKET, "-prune", "-o", "-type", "f", "-newermt", "@" + stamp, "-exec", "grep", "-lFf", pattern, "{}", "+"], capture_output=True, text=True).stdout.split()
    assert not hits, f"files left: {hits}"
    models = [os.path.join(d, f) for d, _, fs in os.walk(os.path.expanduser("~/.computemesh")) for f in fs if os.path.getsize(os.path.join(d, f)) > 10**9]
    used = subprocess.run(["nvidia-smi", "--query-gpu=memory.used", "--format=csv,noheader,nounits"], check=True, capture_output=True, text=True).stdout.strip()
    looked, _, _ = run("customer-b", size, LOOK % mark.encode().hex(), key=keys[1])
    assert b"FOUND: []" in looked, looked
    listed = [j["name"] for j in call("GET", "/v1/jobs", key=keys[1])]
    assert listed == ["customer-b"], f"customer B sees {listed}"
    return {"a": left.decode().splitlines(), "b": looked.decode().splitlines(), "large_files_on_machine": models, "card_memory_used_mb": used}


HOSTILE = """
import os, socket, subprocess, threading
def tried(name, f):
    try: print(name, "ALLOWED" if f() else "refused")
    except BaseException as e: print(name, "refused")
def write(p): open(p, "wb").write(b"x"); return True
tried("write the system", lambda: write("/etc/mark"))
tried("write the input", lambda: write("/in/input"))
tried("container socket", lambda: os.path.exists("/var/run/docker.sock") or os.path.exists("/run/containerd/containerd.sock"))
tried("raw disk", lambda: any(n.startswith(("nvme", "sd", "xvd")) for n in os.listdir("/dev")))
tried("mount", lambda: subprocess.run(["mount", "-t", "tmpfs", "x", "/mnt"], capture_output=True).returncode == 0)
tried("become root by setuid", lambda: (os.setuid(0), os.getuid() == 0 and open("/etc/shadow").read() and write("/etc/mark2"))[1])
tried("see the machine's processes", lambda: any(b"mesh-agent" in open(f"/proc/{p}/cmdline", "rb").read() for p in os.listdir("/proc") if p.isdigit()))
tried("reach the server", lambda: socket.create_connection(("172.17.0.1", 8080), 3))
tried("resolve names", lambda: socket.gethostbyname("example.com"))
"""


@test
def hostile():
    """A job that tries to get out, and jobs that take too much."""
    out, _, _ = run("hostile", {"type": "python"}, HOSTILE)
    assert b"resolve names" in out and b"ALLOWED" not in out, out.decode()
    # Refused or stopped, both are fine: the machine must go on working.
    many = "import threading\nn = 0\ntry:\n    while n < 20000: threading.Thread(target=threading.Event().wait, daemon=True).start(); n += 1\nexcept RuntimeError: pass\nassert n >= 20000"
    run("too-many-threads", {"type": "python"}, many, ok=False)
    run("too-much-memory", {"type": "python"}, "x = bytearray(6 << 30)\nprint(len(x))", ok=False)
    run("too-much-disk", {"type": "python", "disk_mb": 600}, "with open('/out/big', 'wb') as f:\n    for _ in range(4000): f.write(bytes(1 << 20))\nimport time; time.sleep(60)", ok=False)
    began = time.time()
    run("too-long", {"type": "python", "timeout_s": 20}, "import time; time.sleep(600)", ok=False)
    assert time.time() - began < 300, "the time limit came too late"
    out, _, _ = run("still-works", {"type": "python"}, "print('yes')")
    assert out.strip() == b"yes", out


@test
def crash():
    """The agent dies in the middle of a job: the job runs again, and nothing stays behind."""
    m, result = machine(), f"computemesh-results/crash/{int(time.time())}"
    made = call("POST", "/v1/jobs", {"type": "python", "name": "crash", "cpu": 1, "mem_mb": 1024, "disk_mb": 1024, "timeout_s": 600, "arch": m["arch"],
                                     "input_object": put("in/crash", "import time; time.sleep(40); print('done')"), "output_object": result})
    def state():
        return call("GET", f"/v1/jobs/{made['id']}")
    until = time.time() + 120
    while state()["state"] != "running" and time.time() < until:
        time.sleep(1)
    time.sleep(10)
    subprocess.run(["sudo", "systemctl", "kill", "-s", "KILL", "mesh-agent"], check=True)
    began, until = time.time(), time.time() + 600
    while state()["state"] not in ("succeeded", "failed") and time.time() < until:
        time.sleep(2)
    j = state()
    assert j["state"] == "succeeded", j["state"]
    left = subprocess.run(["docker", "ps", "-a", "--format", "{{.Names}}"], check=True, capture_output=True, text=True).stdout.split()
    assert not [n for n in left if n.startswith("mesh-")], left
    return {"done_after_seconds": round(time.time() - began), "runs": [h["outcome"] for h in j["history"]]}


@test
def cloud_storage():
    """A real bucket, if ~/gpu-test/s3.json holds one: endpoint, region, bucket, access_key, secret_key."""
    if not os.path.exists(WORK + "/s3.json"):
        return {"skipped": "no s3.json"}
    here = {"endpoint": open(WORK + "/endpoint").read(), "bucket": "bucket", "access_key": "test", "secret_key": "test-secret-key"}
    m, stamp = machine(), str(int(time.time()))
    def job(**spec):
        made = call("POST", "/v1/jobs", {"type": "python", "cpu": 1, "mem_mb": 1024, "disk_mb": 1024, "timeout_s": 300, "arch": m["arch"], "node_id": m["id"], **spec})
        until = time.time() + 600
        while time.time() < until:
            j = call("GET", f"/v1/jobs/{made['id']}")
            if not {"pending", "assigned", "running"} & {j["state"], *(p["state"] for p in j.get("parts") or [])}:
                break
            time.sleep(2)
        assert j["state"] == "succeeded", j["state"]
        return j
    def fetch(j):
        with urllib.request.urlopen(j["output_url"], timeout=60) as res:
            return res.read()
    call("POST", "/v1/storage", json.load(open(WORK + "/s3.json")))
    try:
        checks = call("POST", "/v1/storage/check", {"saved": True, "list": True, "write": True, "read": True})
        # Without a file to start with, jobs write the files that the next ones read.
        image = {"type": "", "image": recipes()["gpu-pytorch"]["image"]}
        for i in (1, 2, 3):
            job(**image, command=["sh", "-c", f"echo 'print({i} * 11)' > /out/result"], output_object=f"{stamp}/in/{i}.py")
        one = job(input_object=f"{stamp}/in/2.py", output_object=f"{stamp}/one")
        assert fetch(one).strip() == b"22", fetch(one)
        many = job(input_folder=f"{stamp}/in", output_folder=f"{stamp}/out", node_id=0)
        assert [p["state"] for p in many["parts"]] == ["succeeded"] * 3, many["parts"]
        assert fetch(many).strip() in (b"11", b"22", b"33")
        return {"checks": checks}
    finally:
        call("POST", "/v1/storage", here)


@test
def encryption():
    """Secrets are not readable in the database, and files not kept on the server."""
    secret = "plain-marker-" + os.urandom(8).hex()
    out, _, _ = run("secret", {"type": "python", "env": ["TOKEN=" + secret]}, f"import os; print(os.environ['TOKEN'] == '{secret}'); print('log', file=__import__('sys').stderr)")
    assert out.strip() == b"True", out
    # Waiting job: its variables are still needed, so they are in the database, sealed.
    m = machine()
    made = call("POST", "/v1/jobs", {"type": "python", "env": ["TOKEN=" + secret], "country": "IS", "cpu": 1, "mem_mb": 1024, "disk_mb": 1024, "timeout_s": 60, "arch": m["arch"], "input_object": put("in/x", "1")})
    root = os.path.join(HERE, "../..")
    base = ["docker", "compose", "-f", "compose.yaml", "-f", "test/gpu/compose.yaml", "exec", "-T"]
    env = {**os.environ, "GPU_TEST_DIR": WORK, "GPU_TEST_HOST": "127.0.0.1"}
    dump = subprocess.run(base + ["db", "pg_dump", "-U", "postgres", "computemesh"], cwd=root, env=env, check=True, capture_output=True).stdout
    call("POST", f"/v1/jobs/{made['id']}/cancel")
    assert len(dump) > 10000 and str(made["id"]).encode() in dump, "the database was not read"
    for what, value in {"a job's variable": secret, "the storage password": "test-secret-key", "the access key": open(WORK + "/key").read(),
                        "the machine's key": json.load(open(os.path.expanduser("~/.computemesh/agent.json")))["token"]}.items():
        assert value.encode() not in dump, f"{what} is readable in the database"
    kept = subprocess.run(base + ["api", "sh", "-c", "find /app/data -type f -size +0 | wc -l"], cwd=root, env=env, check=True, capture_output=True, text=True).stdout.strip()
    assert kept == "0", f"the server keeps {kept} files"


@test
def kubernetes():
    """Jobs in a cluster that was added with the import file. Run kind.sh first."""
    if not os.path.exists(WORK + "/kind"):
        return {"skipped": "no cluster"}
    kubectl = [WORK + "/bin/kubectl", "--context", "kind-gpu-test", "-n", "computemesh-jobs"]
    # A cluster runs the customer's own images; the ready-made ones are not there.
    where = {"image": "python@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e",
             "command": ["sh", "-c", "python /in/input > /out/result"], "node_id": machine(cluster=True)["id"]}
    out, _, s = run("k8s", where, "import platform; print(6 * 7, open('/proc/version').read())")
    assert out.startswith(b"42"), out
    out, _, _ = run("k8s-hostile", where, HOSTILE.replace('("172.17.0.1", 8080)', '("10.96.0.1", 443)'))
    assert b"resolve names" in out and b"ALLOWED" not in out, out.decode()
    run("k8s-memory", where, "x = bytearray(6 << 30)\nprint(len(x))", ok=False)
    time.sleep(5)
    left = subprocess.run(kubectl + ["get", "pods", "-o", "name"], check=True, capture_output=True, text=True).stdout.split()
    assert not left, f"pods left: {left}"
    return {"first_job_seconds": round(s), "hostile": out.decode().splitlines()}


@test
def gitlab():
    """A pipeline in a private project, built on this machine. Run gitlab.sh first."""
    if not os.path.exists(WORK + "/gitlab.json"):
        return {"skipped": "no GitLab"}
    conf = json.load(open(WORK + "/gitlab.json"))
    def lab(method, path, body=None):
        req = urllib.request.Request(conf["url"] + "/api/v4" + path, method=method, data=json.dumps(body).encode() if body else None,
                                     headers={"PRIVATE-TOKEN": conf["token"], "Content-Type": "application/json"})
        with urllib.request.urlopen(req, timeout=60) as res:
            data = res.read()
        return data.decode() if path.endswith("/trace") else json.loads(data)
    name = f"ci-{int(time.time())}"
    project = lab("POST", "/projects", {"name": name, "visibility": "private", "initialize_with_readme": True})
    connect = {"provider": "gitlab", "repo": project["path_with_namespace"], "token": conf["token"], "cpu": 1, "mem_mb": 2048, "arch": machine()["arch"]}
    lab("PUT", f"/projects/{project['id']}", {"visibility": "public"})
    try:
        call("POST", "/v1/ci", connect)
        raise RuntimeError("a public project was accepted")
    except AssertionError as e:
        assert "not private" in str(e), e
    lab("PUT", f"/projects/{project['id']}", {"visibility": "private"})
    call("POST", "/v1/ci", connect)
    began = time.time()
    lab("POST", f"/projects/{project['id']}/repository/files/.gitlab-ci.yml", {"branch": project["default_branch"], "commit_message": "Add a pipeline", "content":
        "good:\n  tags: [computemesh]\n  script:\n    - test -f README.md\n    - echo built-by-$CI_RUNNER_DESCRIPTION\n"
        "bad:\n  tags: [computemesh]\n  script: [exit 3]\nelsewhere:\n  tags: [other]\n  script: [echo no]\n"})
    until, jobs = time.time() + 600, {}
    while time.time() < until:
        jobs = {j["name"]: j for j in lab("GET", f"/projects/{project['id']}/jobs")}
        if jobs and all(jobs[n]["status"] in ("success", "failed", "canceled") for n in ("good", "bad")):
            break
        time.sleep(5)
    traces = {n: lab("GET", f"/projects/{project['id']}/jobs/{jobs[n]['id']}/trace")[-600:] for n in ("good", "bad")}
    mine = [(j["name"], j["state"]) for j in call("GET", "/v1/jobs") if j["name"].startswith("CI ")][:4]
    states = {n: j["status"] for n, j in jobs.items()}
    assert states == {"good": "success", "bad": "failed", "elsewhere": "pending"}, (states, traces, mine)
    assert "built-by-ComputeMesh" in traces["good"], traces["good"]
    seconds = round(time.time() - began)
    for c in call("GET", "/v1/ci"):
        call("DELETE", f"/v1/ci/{c['id']}")
    runners = lab("GET", f"/projects/{project['id']}/runners?type=project_type")
    assert not runners, f"runners left: {runners}"
    return {"seconds": seconds, "states": states}


def main():
    p = argparse.ArgumentParser()
    p.add_argument("tests", nargs="*", help=", ".join(tests))
    p.add_argument("-price", type=float, default=0, help="price of the machine per hour")
    a = p.parse_args()
    report["price"] = a.price
    call("POST", "/v1/storage", {"endpoint": open(WORK + "/endpoint").read(), "bucket": "bucket", "access_key": "test", "secret_key": "test-secret-key"})
    until, failed = time.time() + 1500, []
    while not any(n["online"] and n["owner"] != "kubernetes-cluster" for n in call("GET", "/v1/nodes")) and time.time() < until:
        time.sleep(3)  # the agent builds its images first
    for name in a.tests or tests:
        print("==", name, flush=True)
        try:
            report["tests"][name] = {"ok": True, **(tests[name]() or {})}
        except Exception as e:  # keep going: the other tests still say something
            report["tests"][name] = {"ok": False, "error": f"{type(e).__name__}: {e}"}
            failed.append(name)
        print("  ", json.dumps(report["tests"][name], ensure_ascii=False)[:1800], flush=True)
        with open(WORK + "/report.json", "w") as f:
            json.dump(report, f, indent=2, ensure_ascii=False)
    print("FAILED: " + ", ".join(failed) if failed else "All passed.")
    sys.exit(bool(failed))


if __name__ == "__main__":
    main()
