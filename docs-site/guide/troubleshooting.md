# Troubleshooting

## A job does not start

Open the job: it says why it is waiting.

| Reason | What to do |
|---|---|
| No machine fits | Lower the size, the latency limit or the location rule |
| The chosen machine is offline | Pick another, or wait |
| An agreement limits it | Check the partner's hours, longest job and highest price |
| The price is above your limit | Raise the highest price, or choose another machine |
| Maintenance now or soon | Wait until it is over, or choose another machine |
| Only gVisor machines are free | Allow **Standard** isolation, if it suits your data |

If ComputeMesh refuses the job because of missing credit, ask the operator to add some. See [what happens when credit runs out](./pricing#what-happens-when-my-credit-reaches-zero).

## A job fails

| Sign | Likely cause |
|---|---|
| `exit status 137` | Out of memory, or out of time. Give it more |
| "used more disk than it asked for" | It wrote more than its disk size. Raise the disk |
| "Read-only file system" | Write to `/out`, to `/data` if the job has a volume, or to `/tmp` in a pod |
| No connection to a website | Jobs have no network. Put what they need in the image |
| No logs on computemesh.io | Tick the option to keep logs when you deploy |

A job whose own program fails is charged for the time it used. See [Pricing](./pricing).

## A machine shows as offline

1. Check that the computer is on and can reach the ComputeMesh server over HTTPS.
2. Check that Docker or the virtual machine tool is running.
3. Restart the computer: the agent starts again by itself.
4. If it was removed, add it again with a new command.

## A machine did not pass its check

The message says what the test job answered.

1. Check that Docker or the virtual machine tool is running, and that the disk is not full.
2. With a graphics card, run `nvidia-smi`. If it fails, restart the machine or install the driver again.
3. Choose **Manage**, **Check and maintenance**, **Check again**.

## SSH does not connect

- The pod must be running, and the machine must [offer SSH](./provider-machines#offer-ssh).
- The owner's firewall must allow the port. Behind a router, it must be forwarded.
- Use the private key that belongs to the public key in the job.
- If the fingerprint differs from the one on the job's page, do not continue.

## Get help

Ask in the [project's issues](https://github.com/ComputeMesh/ComputeMesh/issues). They are public, so leave out keys, names and customer data. Report security problems [privately](https://github.com/ComputeMesh/ComputeMesh/blob/main/SECURITY.md). There is no paid support or guaranteed response time during the preview.
