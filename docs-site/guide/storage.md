# Storage and data

Job files can stay in your own cloud storage. They then move directly between your storage and the machine, with links that expire.

![ComputeMesh holds your key encrypted and hands the machine links that expire. Files move directly between your storage and the machine.](/storage-links.svg)

## Connect your storage

For files up to 5 GB.

**Once:** on the **Storage** page, choose your service and enter its details.

| Service | What you enter |
|---|---|
| Amazon S3 | Bucket, region, access key and secret key |
| Google Cloud Storage | Bucket, and an [HMAC key](https://docs.cloud.google.com/storage/docs/authentication/hmackeys) of a service account that can use only this bucket |
| Azure Blob Storage | Container, storage account name and its access key |
| Other S3 storage | The service's address, bucket, region and keys. For Cloudflare R2, Backblaze B2, Wasabi, Hetzner, MinIO, Ceph and others that speak S3 |

**Each job:** in **Deploy job**, pick a file from the list and deploy. The result is saved back to your storage.

- The files are yours: you keep them and pay for the storage.
- Your secret key is stored encrypted. Machines never receive it, only short-lived links to the files of one job.
- Use a key that can only read, write and list this one bucket. ComputeMesh never deletes your files, so the right to delete is not needed.
- **An Azure access key opens the whole storage account.** Create a storage account that holds nothing else.
- The machine's owner can read the data of jobs that run on it.
- On virtual machine providers, input and result must fit the machine's 10 GB virtual disk.
- To work through many files at once, [choose a folder](./run-jobs#run-a-whole-folder-on-many-machines).
- Splitting and result checks work with uploaded files only. The file list shows up to 1,000 files.

If you prefer not to give ComputeMesh a key, paste **signed links** that you make yourself instead, one to read and one to write. For Azure, make them as [service SAS links](https://learn.microsoft.com/en-us/rest/api/storageservices/create-service-sas).

## Test the connection

Connecting always checks that the files can be listed. To test more, open **Test the connection (advanced)** in the form, or choose **Test connection** once the storage is connected. Tick **All tests** or only some, and a folder if your key is limited to one.

| Test | What it does |
|---|---|
| List | Reads the names of the files |
| Write | Adds one small file named `computemesh-test-` and some random letters |
| Read | Reads that file back. Without Write, it opens the first file it finds |
| Delete | Deletes the test file again. Needs Write |

Only the test file is ever changed or deleted. Without Delete, it stays in your storage. Each test shows whether it worked, or what the storage answered.

## SFTP

SFTP servers cannot be connected directly. They have no links that expire, so the machine would need your password. Two ways around it:

- Copy the files to a bucket first, for example with [rclone](https://rclone.org/sftp/).
- Run a gateway that offers the SFTP server's files as S3, such as [`rclone serve s3`](https://rclone.org/commands/rclone_serve_s3/), and connect it as **Other S3 storage**. rclone calls this command experimental. The gateway needs HTTPS, its own keys, and an address the machines can reach.

## Volumes: keep files between runs

![A job saves /data to your storage at its end, and the next job with the same volume name gets it back.](/volume.svg)

Give a job a **Volume** name. Its files are at `/data`, saved to your connected storage when the job ends or loses its machine, and restored for the next job with the same name, on any machine.

- Saved when the job ends by itself, also with an error, when it reaches its time limit, and when you choose **Finish** on a pod.
- Saved when a provider takes back or removes the machine. The job is stopped 20 to 75 seconds before the countdown ends, depending on how much there is to save. It then starts again on another machine with these files.
- If the upload is not done when the countdown ends, the last saved copy stays. This can happen with several GB on a slow connection.
- **Not** saved when you cancel the job, when the provider stops the agent on the machine, or when the machine fails. The last saved copy stays.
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
