# Long work that survives a stop

A provider can take a machine back with 2 minutes' notice. The job then starts again on another machine, from its first command. With a volume and a few lines of code it goes on from where it was.

**You need:** [connected storage](./storage), and a container or gVisor machine. Virtual machines have no volumes.

## 1. Save progress as you go

```python
import json, os, signal, sys, time

STATE = "/data/state.json"
state = json.load(open(STATE)) if os.path.exists(STATE) else {"step": 0, "sum": 0}
print("starting at step", state["step"], flush=True)

def save():
    with open(STATE + ".new", "w") as f:
        json.dump(state, f)
    os.replace(STATE + ".new", STATE)          # never half a file

def stop(*_):
    global stopping
    stopping = True

stopping = False
signal.signal(signal.SIGTERM, stop)

while state["step"] < 100:
    state["sum"] += state["step"]              # your real work goes here
    state["step"] += 1
    time.sleep(0.1)
    if stopping or state["step"] % 10 == 0:
        save()
    if stopping:
        sys.exit("stopped, progress saved")

with open("/out/result", "w") as f:
    f.write(f"{state['sum']}\n")
```

Three things matter:

- **Look first.** The script reads `/data` when it starts.
- **Save often.** A machine that fails gives no warning, and its volume is not saved. What you also write to your own storage is safe.
- **End with an error when you are stopped.** The job then counts as interrupted, not as done, and starts again elsewhere.

## 2. Run it

1. Put the script in your storage as `steps.py`.
2. Choose **Deploy job**, **Run my own code**, **Custom container**, and an image with Python, pinned by digest.
3. As the command, enter `exec python /in/input`. With `exec`, the program itself gets the signal.
4. Pick `steps.py` as the input, and give the job a **Volume** name.

## What happens at a stop

![The program is warned, its volume is saved, and the job starts again on another machine.](/take-back.svg)

| Moment | What happens |
|---|---|
| The provider takes the machine back | A 2 minute countdown starts, and your program gets `SIGTERM` |
| Your program saves and ends | ComputeMesh saves `/data` to your storage. The run is free |
| Another machine fits | The job starts there, with `/data` restored |

We ran this script in a container, stopped it after 4 seconds and started it again with the same `/data`. It went on at step 28 and gave the right sum, 4950.

If you cannot accept a stop at all, [book the machine](./bookings).
