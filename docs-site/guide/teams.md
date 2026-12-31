# One job on several machines

Some work is too big for one machine, or faster on several: distributed training, simulations, or a database with several nodes. You can run one job on up to 50 machines that work together.

![The machines of one job reach each other over an encrypted network. Jobs of other companies cannot reach them.](/team-network.svg)

## What you need

- Machines you have [booked](./bookings#book-several-machines-together), or your own.
- They stand in one private network, and their owner has [checked it](./provider-machines#group-machines-in-one-private-network). Such machines show a group, such as "Group 48213 · 4 servers connected", and a button to book them together. If it also says "cannot run one job together", choose others.
- They run Linux with Docker and gVisor. Isolated machines (VM) cannot do this yet.

## Start it

Choose **Deploy**, pick one of the machines, turn on **Run this job on several machines at once** and say how many. In the [API](./api), set `node_id` and `nodes`.

The same program starts on each machine, once all of them are connected. If one of them is busy with another job, the others wait, and their time limit goes on.

## How the machines find each other

| Name | What it is |
|---|---|
| `node-1`, `node-2`, … | The machines of this job. Use the names like any host name, with any port |
| `NODE_RANK` | Which one this is, starting at 0 |
| `NNODES` | How many there are |
| `MASTER_ADDR`, `MASTER_PORT` | `node-1` and `29500` |

PyTorch reads these variables. For example, on machines with one graphics card each:

```sh
torchrun --nnodes $NNODES --node-rank $NODE_RANK --nproc-per-node 1 \
  --master-addr $MASTER_ADDR --master-port $MASTER_PORT train.py
```

Let your program listen on `0.0.0.0` and on a port from 1024 on.

To look around, give the job your [SSH key](./pods). You get a shell on each machine, and from there you reach the others by name.

## Who can reach what

- Your job's machines reach each other, on all ports. Nobody else does.
- Another customer's job cannot reach yours, even if it runs in the same rack and private network.
- Your job does not see the provider's network or the internet.
- Everything between the machines is encrypted, with keys made for this run only. It goes directly from machine to machine, not through ComputeMesh.

## Results and failures

- Each machine has its own result. In your storage, node-1 writes the name you gave; the others add `.node-2`, `.node-3` and so on.
- If one machine's part fails, or you cancel one, all of them stop. Save checkpoints, so that you can go on from there.
- If a machine is lost for a while, its part starts again there and connects again. Your program has to cope with that, or stop.

## How fast it is

The provider's network sets the limit, and encryption and the sandbox take a part of it. In our test on two cloud servers with 4 processors each, a network of 9.5 Gbit/s left about 6 Gbit/s for the job. PyTorch training on their processors worked. So did training on two servers with an NVIDIA Tesla T4 each: on a network of 4.9 Gbit/s, the cards exchanged about 2 Gbit/s. More cards across machines are not tested yet. Measure it with your own program first. Special network cards for clusters, such as InfiniBand, are not used, so this does not suit training that sends very much between machines all the time.
