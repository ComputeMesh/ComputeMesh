# Web apps in pods

Run a dashboard, demo or internal tool on a machine and open it in your browser. You choose **Open app**: there is nothing to install, no SSH key and no port forwarding.

The browser connects straight to the machine over HTTPS. The app's traffic does not pass through ComputeMesh.

![You choose Open app, ComputeMesh gives your browser a link that works once, and the browser then talks straight to the machine.](/web-app.svg)

::: info Where it works
The operator must switch web apps on, and the machine must [offer SSH and web apps](./provider-machines#offer-ssh). See [Feature availability](./availability).
:::

## Start an app

1. Choose **Run my own code**, **Custom container** and an image, pinned by digest.
2. Leave the command empty to use the image's own, or enter one.
3. Enter the **Web app port**, the port your app listens on, from 1024 to 65535.
4. When the job runs, choose **Open app** on its page. The first app on a machine can take a few minutes to get its secure address.

## What your app must do

- Listen on that port, on `127.0.0.1` or all addresses, and speak plain HTTP. ComputeMesh adds HTTPS.
- Run as an ordinary user, not root.
- Write only to `/tmp`, `/out`, or `/data` if the job has a [volume](./storage#volumes-keep-files-between-runs).
- Work without the internet, unless the job has network access, which is for your own machines only.

WebSockets and streamed answers work.

## Who can open it

- Only people in your company who may run jobs. There is no public link.
- **Open app** makes a link that works once, for one minute. The session after it lasts up to 8 hours.
- When someone loses access to ComputeMesh, their session ends within about 15 seconds. If the machine cannot reach ComputeMesh, within 2 minutes.
- The app does not learn who the visitor is. If that matters, let it ask for its own sign-in.

## Good to know

- The app stops when the job's time limit is reached, after 24 hours at most. It is not meant for public websites.
- The machine's owner can read the app's data, and people who open it see the machine's address.
