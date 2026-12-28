# Rent a Kubernetes cluster

A provider can let partners rent a small Kubernetes cluster on a machine.

1. In the Marketplace, choose **Rent cluster** and pick processors, memory and hours (1 to 24).
2. When it is ready, download the access file (kubeconfig).
3. Use `kubectl` as usual.
4. Choose **Release cluster**. The virtual machine and everything in it are deleted.

## What you get

- A cluster in a virtual machine of its own, on a machine with at least 2 GB of memory to share.
- Administrator rights in one namespace, `workspace`. Privileged pods and host access are refused.
- Internet access, but no access to the provider's computer or private network.

::: warning Current limit
`kubectl` works only on the computer that hosts the cluster. Using a rented cluster from elsewhere is not built yet.
:::
