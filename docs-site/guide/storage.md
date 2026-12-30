# Storage and data

Job files can stay in your own S3-compatible storage. They then move directly between your storage and the machine, with links that expire.

## Connect your storage

Use your own S3-compatible bucket, for files up to 5 GB.

**Once:** on the **Storage** page, enter the bucket name, region, access key and secret key. ComputeMesh checks them straight away.

**Each job:** in **Deploy job**, pick a file from the list and deploy. The result is saved back to your bucket and can also be downloaded from the job's page.

- The bucket is yours: you keep the files and pay for the storage.
- Your secret key is stored encrypted. Machines never receive it, only short-lived links to the files of one job.
- Create a key that can only read, write and list this one bucket.
- The machine's owner can read the data of jobs that run on it.
- On virtual machine providers, input and result must fit the machine's 10 GB virtual disk.
- Splitting and result checks work with uploaded files only. The file list shows up to 1,000 files.

If you prefer not to give ComputeMesh a key, paste **signed links** that you make yourself instead, one to read and one to write.

## Volumes: keep files between runs

Give a job a **Volume** name. Its files are at `/data`, saved to your connected storage when the job ends, and restored for the next job with the same name, on any machine.

- Saved when the job ends by itself, also with an error. A cancelled, cut-off or out-of-time job keeps the last saved copy.
- A job whose machine is taken back keeps its changes only if it stops during the countdown.
- Container and gVisor machines only, not virtual machines.
- One job uses a volume at a time. It can hold up to the job's disk limit, 5 GB at most.
- Links between files are not kept.
- The machine's owner can read it.

## Bring your own model

Put the model file in your connected storage, then choose it under **Model file** when deploying. The job finds it at `/model/` and its full path in the `MODEL` variable.

- The machine deletes the file when the job ends.
- Tick **Keep the model on the machine** to start the next job there faster. The machine then keeps up to 30 GB of models and deletes those used longest ago first. Run a job with the box unticked to have the kept copy deleted with it.
- Models are separate for each account. The machine's owner can read them while they are there.
- One file, up to 5 GB. Virtual machine providers also need it to fit their 10 GB virtual disk, so use smaller models there.
