# Deploy Your First Worker

By the end of this guide, you will deploy a minimal JavaScript handler onto a running node and publish it through a gateway as a publicly reachable HTTP endpoint.

## When to use this and prerequisites

`frp-panel` embeds a `workerd`-based function runtime on managed nodes for lightweight, stateless HTTP endpoints, webhook receivers, or health checks—without running extra containers or Node.js servers.

Before you start, confirm:

1. **At least one target node is online** (see [Installation](../getting-started/install) and [Quickstart](../getting-started/quickstart)).
   - Automatic runtime installation from the console currently supports **Linux (`amd64` or `arm64`)** nodes. On other platforms or offline environments, provide a compatible `workerd` binary on `PATH`, in the working directory, or via `AGENT_WORKER_WORKERD_BINARY_PATH`.
   - Ensure `AGENT_FEATURES_ENABLE_FUNCTIONS` has not been disabled on that node (default is `true`).
2. **For public access, a gateway with HTTP listening enabled is ready** (see Step 1 of [Publish an Internal Website](./services); this guide assumes `gw-public` listens on HTTP port `8080` and `api.example.com` resolves to `203.0.113.10`).

> [!NOTE]
> Creating or deploying a Worker does **not** automatically download `workerd` in the background. If `workerd` is missing on the target node, deployment fails cleanly and you can install it from the Worker details page in Step 2.

## Step 1: Create the Worker and add minimal code

1. In the console sidebar under **Applications**, open **Worker** and click **Create**.
2. Enter a **Name** (for example `hello-worker`) and check the target deployment node (such as `node-home`).
3. Leave the entry filename as `entry.js` and replace the editor code with this minimal ES Module handler:

```js
export default {
  async fetch(req, env) {
    const url = new URL(req.url);
    return Response.json({
      ok: true,
      method: req.method,
      path: url.pathname,
      time: new Date().toISOString(),
    });
  },
};
```

4. Click **Create and deploy**.

![Worker code editor and deployment status](/images/v2/workers/en-worker.png)

*The Worker details view manages source code, per-node deployments, and published ingress services*

## Step 2: Verify `workerd` and finish deployment

On the Worker's **Details** page, inspect the target node row under **Deployment nodes**:

- **Case A (`workerd` already present)**: The node status transitions to **Running**; proceed directly to Step 3.
- **Case B (`workerd` missing)**: The status reports **Deployment failed** with a missing binary error. Click **Install workerd** on that node row (leave **workerd download URL (optional)** blank to use the default source on Linux `amd64`/`arm64`, or supply an internal mirror URL), wait for installation to finish, and click **Redeploy** until the status becomes **Running**.

> [!WARNING]
> **Redeployment restarts that Worker instance**: Updating code and clicking **Redeploy** stops and restarts that Worker's `workerd` process on the node. It is **not** a zero-downtime hot reload for that Worker, though other tunnels and other Workers on the node continue running.

## Step 3: Publish an HTTP ingress service

Workers listen locally over a Unix domain socket on the node. To expose the Worker externally, publish a service through your gateway:

1. In the **Published services** section on the Worker details page, click **Publish service** (dialog title: **Publish Worker service**).
2. Fill in the dialog:
   - **Ingress gateway**: select `gw-public`
   - **Node**: select `node-home` (note: at most one ingress service is allowed per Worker, node, and gateway combination)
   - **Protocol**: select **HTTP** (Worker publishing supports **HTTP** and **TCP**)
   - **Access address**: enter `http://api.example.com:8080`
3. Confirm creation. The published entry appears under **Published services** and in the main **Services** list.

> [!TIP]
> If you publish with **TCP** instead, set **Access address** to a public port such as `tcp://203.0.113.10:18080`.

## Step 4: Verify the response

From an external machine, call your Worker URL:

```bash
curl -i http://api.example.com:8080/ping
```

Expected output returns `HTTP/1.1 200 OK` with a JSON body similar to:

```json
{"ok":true,"method":"GET","path":"/ping","time":"2026-11-15T12:00:00.000Z"}
```

If DNS has not propagated yet, test against the gateway IP directly with a `Host` header:

```bash
curl -i -H "Host: api.example.com" http://203.0.113.10:8080/ping
```

## Troubleshooting

- **"Install workerd" fails**: Confirm the node runs Linux `amd64` or `arm64` and can reach the download source, or supply a mirror URL / set `AGENT_WORKER_WORKERD_BINARY_PATH` manually and click **Redeploy**.
- **Code edits do not take effect**: Save your changes in the editor first, then click **Redeploy**—redeployment always deploys the last saved version, not an unsaved draft.
- **Cannot publish service**: Verify the node appears under **Deployment nodes**, the gateway has an HTTP listener enabled, and you have not already published a service for the same `(Worker, Node, Gateway)` combination.
- **Inspect runtime errors**: Open **Operations → Debug**, select the deployment node, and check live logs for Worker output.
