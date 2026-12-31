# Run your Python script on a file

You have a Python script and a data file, and want the result back. This takes one job and no container image of your own.

![Write the script, pack it with the data, run it, and get the result.](/script.svg)

**You need:** [connected storage](./storage), and a machine with the ready-made tasks.

## 1. Write the script

Name it `__main__.py`. The job receives one file, so the script and its data travel together in a zip, and the script opens that same zip.

```python
import csv, io, zipfile
from collections import Counter

files = zipfile.ZipFile("/in/input")          # this zip itself
rows = csv.DictReader(io.TextIOWrapper(files.open("sales.csv"), "utf-8"))

total = Counter()
for row in rows:
    total[row["country"]] += float(row["amount"])

with open("/out/result", "w") as out:
    for country, amount in total.most_common():
        out.write(f"{country},{amount:.2f}\n")
```

## 2. Pack it

```sh
zip job.zip __main__.py sales.csv
```

Put `job.zip` in your storage.

## 3. Run it

1. Choose **Deploy job**, **Run my own code**, then **Run Python script**.
2. Pick `job.zip` as the input, and choose a size and a time limit.
3. Choose **Deploy job**.

With this `sales.csv`:

```
country,amount
DE,10.50
FR,7
DE,4.50
```

the result is:

```
DE,15.00
FR,7.00
```

## Good to know

- What you write to `/out/result` is the result. If you write none, it is whatever the script prints.
- There is no network, so `pip install` does not work. For other packages, build your own image and use **Run my own code**, **Custom container**.
- The script itself can also be the input, as a single `.py` file, if it needs no data.
- If the script fails, the job's log shows the error, where logs are kept. You pay for the time used.
