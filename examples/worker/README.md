# Unattended workers: containers, VMs, Kubernetes

Examples for machines that join a Stage main server as workers on boot, with
no one at the keyboard: a container image, a cloud-init VM and a Kubernetes
StatefulSet. They are starting points to adapt, not supported images.
Guide: [Multiple machines](https://stage.hoplabs.dev/docs/guides/self-hosting#multiple-machines).
Contract: [ADR 0034](../../docs/adr/0034-unattended-workers.md),
[docs/runtime.md](../../docs/runtime.md#worker-process).

| File | What |
| --- | --- |
| `Dockerfile` | Debian slim with Stage Worker and the entrypoint below |
| `entrypoint.sh` | Join (a no-op once joined), run the worker, connect harnesses from `STAGE_CONNECT` |
| `statefulset.yaml` | Kubernetes workers named by their pod names, the key from a Secret |
| `cloud-init.yaml` | A VM with a systemd unit that joins and runs the worker on every boot |

Use a release that includes `install-worker.sh`. Pin the worker to the
main server's release. The worker includes the agent CLI and runs without
a desktop app, database or local Stage server.

## 1. Create an enrollment key

In Settings > Connections > Enrollment keys, click **New key**, or where the
CLI reaches the main server:

```sh
stage machine key add --label "build fleet" --expires 365d --out ./enrollment-key
```

The key is shown once. Store it as a secret (a Kubernetes Secret, a Docker
secret, your cloud's secret store), mode `0600`; the worker reads it only from
a file, never from argv. Anyone with the key can add machines: revoke it with
`stage machine key rm ID` (machines it joined keep running). `--max-uses`
limits the machines it adds; re-joins of a machine it knows are free.

## 2. The boot command

Every example runs the same command on every boot:

```sh
stage worker join "$STAGE_JOIN_URL" --key-file "$STAGE_JOIN_KEY_FILE" && stage worker run
```

- Joined, with a working token: nothing happens.
- Removed in Settings, or its token revoked: it joins again and gets its machine
  back, with its tasks.
- Fresh: it joins and adds a machine.

## 3. Pick an identity

A machine is recognized by a fingerprint, from the first of:

1. `--id` / `STAGE_WORKER_ID`: a stable name you pass.
2. The OS machine id (`/etc/machine-id`): VMs and laptops have one; most
   containers do not.
3. A `host-id` file the worker writes in its data dir (`STAGE_DATA_DIR`, here
   `/var/lib/stage`), kept on leave.

| Machine | Identity |
| --- | --- |
| VM or bare metal | Nothing to do: the OS machine id and the disk persist |
| Container with a volume at `/var/lib/stage` | Nothing to do: the `host-id` file persists |
| Container without a volume | `STAGE_WORKER_ID`, for example a StatefulSet pod name (`metadata.name`), an EC2 instance id (`http://169.254.169.254/latest/meta-data/instance-id`), a GCE instance id (`http://metadata.google.internal/computeMetadata/v1/instance/id`, header `Metadata-Flavor: Google`), or a fixed `docker run --hostname` |

One identity is one machine: two live workers with the same id cannot share
it. A rebuilt worker whose old one is gone gets the machine with a new token
and its connections kept; while the old worker is still connected, the join
waits (`--wait`, default 90s) for its channel to end, then fails.

A container without a volume and without an id joins as a new machine on every
start. Pass `--label` (`STAGE_WORKER_LABEL`) to recognize machines in Settings.

## 4. Connect harnesses

After the worker runs, set up its harnesses in Settings > Connections, or from
the machine itself:

```sh
stage worker harness opencode run connect-local --if-disconnected --wait 3m
stage worker harness t3 run pair code=@/run/secrets/t3-code --if-disconnected --wait 3m
```

`--wait` retries while the worker is still starting; `--if-disconnected` makes
the step a no-op on later boots; `FIELD=@FILE` reads a secret from a file.
`stage worker harness` lists the harnesses and their actions. The entrypoint
runs `STAGE_CONNECT` entries the same way.

Claude Code and Codex run as processes on the worker: install them in your
image, sign them in there, and set `STAGE_LOCAL_HARNESSES=1`.

## Docker

```sh
docker build --build-arg STAGE_VERSION=<version> -t stage-worker .
docker run -d --name stage-worker \
  -e STAGE_JOIN_URL=https://stage.example.com \
  -e STAGE_WORKER_LABEL=builder \
  -v "$PWD/enrollment-key:/run/secrets/stage-enrollment-key:ro" \
  -v stage-worker-data:/var/lib/stage \
  stage-worker
```

Drop the `stage-worker-data` volume and pass `-e STAGE_WORKER_ID=builder`
instead to keep the machine across rebuilds without a volume.

## Kubernetes

```sh
kubectl create secret generic stage-enrollment-key --from-file=key=./enrollment-key
kubectl apply -f statefulset.yaml
```

Each pod uses its name as `STAGE_WORKER_ID` and label. Scale down removes
nothing on the main server; remove machines you no longer need in Settings >
Connections (or `stage machine rm ID`).

## VM (cloud-init)

Fill in `cloud-init.yaml` (the release, `STAGE_JOIN_URL`, the key) and pass it
as user data. The `stage-worker` systemd unit joins in `ExecStartPre` and runs
the worker; the VM keeps its machine across reboots.

## Updates

A worker run this way does not update itself (Settings shows why): build a new
image, or rerun the installer, at the main server's new release.
