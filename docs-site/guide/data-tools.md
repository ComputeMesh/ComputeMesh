# Data platforms and SQL

ComputeMesh works with your data tools through files: the tool writes a file to your storage, a job reads it and writes the result back, and the tool loads the result. Any tool that can write to your bucket works this way. There is nothing to install in it.

![Your data platform writes a file to your bucket, a job runs the SQL, and the platform loads the result.](/sql.svg)

::: warning Mind the data
The owner of the machine can read the files of a job. For personal or confidential data, use your own machines, or [hide it](./run-jobs) first. See [data protection](./data-protection).
:::

## Run SQL on files

The ready-made task **Run SQL on files** answers a query with [DuckDB](https://duckdb.org), without a database or a cluster.

- **Input:** a CSV, JSON or Parquet file. It is the table `input`.
- **Several files:** put them in a zip. Each file is a table with the file's name in small letters, such as `orders` for `Orders.csv`.
- **Result:** CSV, JSON Lines or Parquet.
- **Columns:** the job's log lists each table with its columns.

```sql
SELECT country, sum(amount) AS total
FROM input
GROUP BY country
ORDER BY total DESC
```

With several statements, the last one gives the result. The query reads only the job's own files and has no network. If the data is larger than the memory, DuckDB uses the job's disk, so choose enough of it.

From a program, with your [storage connected](./storage):

```sh
curl -X POST "$MESH_SERVER/v1/jobs" \
  -H "Authorization: Bearer $MESH_API_KEY" \
  -d '{
    "type": "sql",
    "env": ["SQL=SELECT country, sum(amount) AS total FROM input GROUP BY country", "FORMAT=parquet"],
    "input_object": "exchange/orders.parquet",
    "output_object": "exchange/totals.parquet",
    "cpu": 4, "mem_mb": 8192, "disk_mb": 20480, "timeout_s": 1800, "arch": "amd64"
  }'
```

A machine needs the task's image first. Providers get it with the [ready-made job images](./providers#ready-made-job-images).

## Snowflake

Create an [external stage](https://docs.snowflake.com/en/sql-reference/sql/create-stage) for the same bucket, here `@exchange`.

```sql
-- 1. Write the input
COPY INTO @exchange/orders.parquet FROM orders
  FILE_FORMAT = (TYPE = PARQUET) HEADER = TRUE SINGLE = TRUE MAX_FILE_SIZE = 4900000000;

-- 2. Run the job, then load its result
COPY INTO totals FROM @exchange/totals.parquet
  FILE_FORMAT = (TYPE = PARQUET) MATCH_BY_COLUMN_NAME = CASE_INSENSITIVE;
```

## Databricks

Give your workspace access to the bucket with an [external location](https://docs.databricks.com/aws/en/connect/unity-catalog/cloud-storage/external-locations). Then read a result with [`read_files`](https://docs.databricks.com/aws/en/sql/language-manual/functions/read_files):

```sql
SELECT * FROM read_files('s3://my-bucket/exchange/totals.parquet', format => 'parquet');
```

Spark writes a folder of files, while a job reads one. Write small data as one file with `coalesce(1)`, or start one job for each file.

## BigQuery

Connect the same Google Cloud Storage bucket.

```sql
EXPORT DATA OPTIONS (uri = 'gs://my-bucket/exchange/orders-*.parquet', format = 'PARQUET')
AS SELECT * FROM shop.orders;

LOAD DATA INTO shop.totals
FROM FILES (uris = ['gs://my-bucket/exchange/totals.parquet'], format = 'PARQUET');
```

A large export makes several files. Start one job for each.

## Airflow

Airflow, Dagster, Prefect and similar tools start a job with the [API](./api) and wait for it. This Airflow task needs an [access key](./roles#access-keys-for-programs) with the **Jobs** role.

```python
import time

import requests
from airflow.sdk import Variable, task


@task
def totals():
    server = "https://computemesh.io/v1/jobs"
    headers = {"Authorization": "Bearer " + Variable.get("computemesh_api_key")}
    job = {
        "type": "sql",
        "env": ["SQL=SELECT country, sum(amount) AS total FROM input GROUP BY country", "FORMAT=parquet"],
        "input_object": "exchange/orders.parquet",
        "output_object": "exchange/totals.parquet",
        "cpu": 2, "mem_mb": 4096, "disk_mb": 10240, "timeout_s": 1800, "arch": "amd64",
    }
    answer = requests.post(server, json=job, headers=headers, timeout=30)
    answer.raise_for_status()
    number = answer.json()["id"]
    while True:
        answer = requests.get(f"{server}/{number}", headers=headers, timeout=30)
        answer.raise_for_status()
        state = answer.json()["state"]
        if state == "succeeded":
            return "exchange/totals.parquet"
        if state in ("failed", "cancelled"):
            raise RuntimeError(f"ComputeMesh job {number} {state}")
        time.sleep(20)
```

Set `max_price` to limit the hourly price, and an execution timeout on the task, as a job waits until a machine is free.

## dbt, Spark and others

- **dbt** runs its SQL inside your data warehouse, so it has nothing to send to a job. Use a job before or after a dbt run.
- **Spark** in a job runs on one machine. ComputeMesh does not build a Spark cluster across machines.
- **Hugging Face and MLflow:** jobs on partners' machines have no network. Put the [model file](./storage#bring-your-own-model) in your storage first, and upload metrics from the result file afterwards.

The examples for Snowflake, Databricks, BigQuery and Airflow follow those products' documentation. They were not run against real accounts.
