# Get started

New here? [Watch the 88-second introduction](https://youtu.be/YTD93y_TZ0U) on YouTube.

ComputeMesh is a marketplace where companies share computing power. **Consumers** run jobs on other companies' machines, and **providers** offer theirs. Your company can be both.

![Consumers connect storage, find a partner, deploy a job and get the result. Providers add servers, set a price, publish their offer and accept companies.](/start.svg)

## Request access

computemesh.io is an early preview for invited companies. To ask for access, [open an issue](https://github.com/ComputeMesh/ComputeMesh/issues) on GitHub. Issues are public, so leave out private details.

Without an invitation you can [try it on your own computer](./try-it) or [host your own server](./hosting).

## Accept the invitation

1. Open the link in the invitation email and choose a password.
2. Sign in at [computemesh.io](https://computemesh.io).
3. If you are a company admin, invite colleagues under **Team**.

## For consumers: run your first job

1. **Connect storage.** On the **Storage** page, add an S3-compatible bucket. Use a key limited to that bucket. See [Storage and data](./storage).
2. **Find a partner.** In **Marketplace**, choose **Request access** on a company. The job can run once they accept and your account has credit, which the operator adds.
3. **Deploy.** Choose **Run a job** on the partner's card, a task, a file from your storage and a size.
4. **Collect the result.** It is written to your bucket. The job's page shows its state, cost and the machine it ran on.

Your own machine works too, and costs nothing: add it first, then deploy to it.

## For providers: share your first machine

1. Choose **Add servers** and run the command it shows on the machine. Then approve the machine under **Hardware**.
2. Set an hourly price.
3. In **Marketplace**, open **Your offer**. A checklist shows what is left before others can find you. The operator approves your offer first.
4. Accept the companies you want to work with under **Partners** in the menu.

See [Share your hardware](./providers), or follow [a complete example](./example).

::: warning Before you send data
A machine's owner can technically read the data of jobs that run there. Read [Shared responsibility](./responsibilities) first.
:::
