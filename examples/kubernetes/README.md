# Kubernetes example: Stage main server

A minimal example for running the Stage main server in a cluster, with
workers on laptops dialing in. It is a starting point to adapt, not a
supported chart. Guide: [Multiple machines](https://stage.hoplabs.dev/docs/guides/machines).
Contract: [docs/runtime.md](../../docs/runtime.md#remote-main-server-and-workers).

| File | What |
| --- | --- |
| `pvc.yaml` | `stage-data`, 1Gi ReadWriteOnce, for `stage.db`, its backups and `stage.lock` |
| `deployment.yaml` | `stage`, one replica, `Recreate`, probes on `/api/health`, the volume at `/data` |
| `service.yaml` | `stage`, ClusterIP on port 7380, for your proxy to reach |
| `networkpolicy.yaml` | `stage`, lets only your proxy's pods reach port 7380 |

## Image

There is no published image. Build one from the repository `Dockerfile` at the
release your workers run, and push it to your registry:

```sh
git checkout v<version>
docker build -t registry.example.com/stage:<version> .
docker push registry.example.com/stage:<version>
```

Workers and the main server must speak the same API version, so update them
together. The image reports build version `dev`, so Settings > Connections flags
every worker's build as different from the server's; that note is harmless.

The image runs as distroless `nonroot` (65532) with
`STAGE_MACHINE_PROFILE=container`: the main server's own machine never runs
local-process harnesses. Connected harnesses (T3, OpenCode) on workers do the
work.

## Apply

Set `image` and `STAGE_PUBLIC_URL` in `deployment.yaml` and your proxy's pod
label in `networkpolicy.yaml`, then:

```sh
kubectl apply -f pvc.yaml -f networkpolicy.yaml -f service.yaml -f deployment.yaml
```

About `networkpolicy.yaml`:

- It needs a CNI that enforces NetworkPolicy, such as Calico or Cilium. On
  others it is accepted and does nothing: check that a pod without the label
  cannot reach `http://stage:7380/api/health`.
- A proxy in another namespace also needs the `namespaceSelector` shown in the
  file.
- Kubelet probes come from the pod's own node, which NetworkPolicy lets
  through. If the pod never gets ready with it, allow the node addresses with
  an `ipBlock`.

## Single replica on a local volume

- One server owns one data dir: it holds a `flock` on `stage.lock` for its
  lifetime, and SQLite needs one writer on a local filesystem. Keep
  `replicas: 1` and `strategy: Recreate`, and do not autoscale it.
- Use a block-backed storage class (cloud disk, local-path, Longhorn, Ceph
  RBD), never NFS or another network filesystem: `flock` and SQLite locking are
  unreliable there.
- Back up the volume. Before migrating, the server copies `stage.db` to
  `/data/backups/` (newest 3 kept).
- `terminationGracePeriodSeconds: 120` covers the server's 100s drain.

## In front of it

The example runs personal Stage. Keep the Service ClusterIP and put an
authenticating HTTPS proxy or ingress in front at `STAGE_PUBLIC_URL`:

- User auth on everything except `/api/worker/*`, which passes through with
  its `Authorization` header unchanged (workers authenticate with machine
  tokens and pairing codes there).
- Keep the request's Host (or rewrite it to an IP literal or a host in
  `STAGE_ALLOWED_ORIGINS`): workers send no `Origin`.
- Do not buffer responses (`GET /api/worker/channel` and
  `/api/notifications/stream` are long-lived SSE streams with a keepalive
  every 15s), and allow request bodies of at least 32 MiB.

Then pair workers from Settings > Connections > Add machine and run
`stage worker join <link>` on each laptop.

For shared access, run a proxy sidecar in the Stage pod and point it at a
Stage loopback listener. Point the Service and HTTP probes at the proxy.
In `networkpolicy.yaml`, change the port to the proxy's.
Keep Stage itself unexposed, preserve the configured public Host and Origin
and set `STAGE_MULTI_USER=1` with the canonical HTTPS `STAGE_PUBLIC_URL`.
The Stage container's OS account can get a private setup or recovery link
through `kubectl exec` and `/stage owner`. [Owner recovery](../../docs/runtime.md#shared-setup-and-owner-recovery)
