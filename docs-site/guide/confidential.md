# Confidential jobs

::: warning In development
Confidential jobs are built but switched **off**, and they have not run on real confidential hardware yet. Until this page says otherwise, a machine's owner can read job data.
:::

A confidential job is meant for data that the machine's owner must not see. It runs in a virtual machine whose memory the processor encrypts, and your own computer checks that virtual machine before it hands over the key.

## How it works

![Seal, start, prove, check, run: the key is sent only after your computer has checked the virtual machine.](/confidential.svg)

1. **Seal.** The `mesh` command encrypts the command, variables and input on your computer.
2. **Start.** A provider's machine starts a small virtual machine that ComputeMesh publishes. It has no login, no network and no remote access.
3. **Prove.** The AMD processor signs a report of exactly what was started. The report also names a key made inside that virtual machine.
4. **Check.** Your computer checks the report against AMD's certificates and the published measurements. If anything differs, the job is cancelled and no key is sent.
5. **Run.** Your computer encrypts the job's key for that one virtual machine. The result and logs come back encrypted, and only you can open them.

ComputeMesh passes on the report and the encrypted key. It cannot open either the job or the key.

## Run one

```sh
mesh confidential seal -image IMAGE@sha256:... -input data.csv -o job.sealed -- ./analyse /in/input /out/result
mesh confidential run -key job.sealed.key -o result.csv
```

- Keep `job.sealed.key` secret and do not lose it. Nobody can recover the job or its result without it.
- Keep `mesh confidential run` open until the job is done, because it holds the key.
- On a server that [keeps job data off it](./hosting#signal-only), upload `job.sealed` to your own storage and add `-input-object` and `-output-object`.

## What others can still see

- The image's name, the CPUs, memory and time limit you ask for
- When the job runs, how long it takes, and the size of the input and result
- That the job ended; whether it succeeded is inside the sealed result

## What it does not protect against

- Someone with physical access to the server and the equipment to attack its memory
- Weaknesses in the processor that are not known or not fixed yet
- A program that leaks its own data, for example through its timing
- The owner stopping the job

## Limits

- Batch jobs on AMD EPYC 7003, 8004 and 9004 processors, up to 64 CPUs
- Public images with gzip layers. The image is kept in memory, so large images need large machines.
- No network, GPU, notebook, SSH, volume or ready-made job type

## What a provider's machine needs

- AMD SEV-SNP switched on in the BIOS, with current firmware, and hyperthreading off
- Linux 6.11 or newer and QEMU 9.1 or newer

The agent checks the machine the same way a consumer does, and does not add one that consumers would refuse.

## Check the virtual machine yourself

Everything in it is built from fixed versions, so you can build it again and compare it with the published measurements:

```sh
guest/build.sh
```
