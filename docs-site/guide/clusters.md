# Rent a Kubernetes cluster

A provider can let partners rent a small Kubernetes cluster on a machine.

::: info Self-hosted servers only
Traffic to the cluster passes through the ComputeMesh server, so this is off in [signal-only mode](./hosting#signal-only) and on computemesh.io.
:::

1. In the Marketplace, choose **Rent cluster** and pick processors, memory and hours (1 to 24).
2. When it is ready, run `mesh kube <number>` on your computer (see below).
3. Use `kubectl` as usual.
4. Choose **Release cluster**. The virtual machine and everything in it are deleted.

## What you get

- A cluster in a virtual machine of its own, on a machine with at least 2 GB of memory to share.
- Administrator rights in one namespace, `workspace`. Privileged pods and host access are refused.
- Internet access, but no access to the provider's computer or private network.

## Use it from your computer

![kubectl on your computer reaches the cluster through the ComputeMesh server, which cannot read the traffic.](/rented-cluster.svg)

Create an access key with the **Jobs** role, then:

```sh
export MESH_SERVER=https://your-server
export MESH_API_KEY=cm_...
mesh kube 42
```

It writes `cluster-42.kubeconfig` and stays running. In another terminal:

```sh
kubectl --kubeconfig cluster-42.kubeconfig get pods
```

The traffic passes through the ComputeMesh server to the machine, which accepts no inbound connections. `kubectl` encrypts it all the way to the cluster, so the server cannot read it. Stop the command to disconnect.

Build the command with `go build ./cmd/mesh`, or download `/downloads/mesh-<system>-<processor>` from a server that publishes agent downloads.
