# `docker/`: Service and infra images

The `backend.ai-*` dockerfiles in this directory are built and published to
Docker Hub for every release tag by `.github/workflows/docker-images.yml`.
The workflow runs one `docker buildx bake` invocation (`docker-bake.hcl` at the
repository root) for both architectures (`linux/amd64` and `linux/arm64`).
`scripts/list-dockerfiles.sh` stays the publishing allowlist: the workflow
fails when it and the bake targets drift apart
(`scripts/check-bake-targets.sh`). The remaining dockerfiles are runtime
helper images and are not published.

## Published images

All published images are thin layers over a shared, **unpublished** base image
(`backend.ai-base.dockerfile`) that installs every backend.ai package once:

- Every image contains **all** backend.ai packages and the full `backend.ai`
  CLI. The images differ only in their default command, prepared directories
  and service extras (for example, the agent's Docker CLI and entrypoint, and
  the client's `openssh-client` for `backend.ai ssh` and `backend.ai scp`).
- The runtime stage starts from `python:<version>-slim`. Compilers, `-dev`
  packages, `git` and `curl` are not in the images, so install plugins as built
  wheels, not from source.
- A host running several services downloads the shared base layers once. The
  per-service layers are a few KB.
- The same-version rule below is structural: one base build feeds all seven
  images of a release.

| Dockerfile | Docker Hub | Role |
|---|---|---|
| `backend.ai-manager.Dockerfile` | [lablup/backend.ai-manager](https://hub.docker.com/r/lablup/backend.ai-manager) | Cluster control plane: API, scheduling, DB access |
| `backend.ai-agent.dockerfile` | [lablup/backend.ai-agent](https://hub.docker.com/r/lablup/backend.ai-agent) | Compute node daemon: spawns kernel containers via the host Docker daemon (DooD) |
| `backend.ai-storage-proxy.dockerfile` | [lablup/backend.ai-storage-proxy](https://hub.docker.com/r/lablup/backend.ai-storage-proxy) | Storage volume management and data transfer |
| `backend.ai-webserver.dockerfile` | [lablup/backend.ai-webserver](https://hub.docker.com/r/lablup/backend.ai-webserver) | Web UI host and HTTP session gateway |
| `backend.ai-appproxy-coordinator.dockerfile` | [lablup/backend.ai-appproxy-coordinator](https://hub.docker.com/r/lablup/backend.ai-appproxy-coordinator) | App proxy control plane |
| `backend.ai-appproxy-worker.dockerfile` | [lablup/backend.ai-appproxy-worker](https://hub.docker.com/r/lablup/backend.ai-appproxy-worker) | App proxy data plane (in-session app traffic) |
| `backend.ai-client.dockerfile` | [lablup/backend.ai-client](https://hub.docker.com/r/lablup/backend.ai-client) | CLI / SDK client environment |

**Tagging scheme**

| Tag | Meaning |
|---|---|
| `<version>` (for example, `26.9.0`, `26.9.0rc1`) | The normalized package version of the release tag that built the image |
| `latest` | Applied to **any** final (non-prerelease) release. An rc, alpha or beta release never moves it. This includes hotfixes cut from older release branches, so `latest` can move *backwards*; pin explicit versions in production |

**Build contract.** The base image takes `PYTHON_VERSION` (from `pants.toml`)
and `PKGVER` (normalized `VERSION`) and installs the release wheels staged in
`dist/`. For a version already released to PyPI, it falls back to PyPI. The
service dockerfiles take only `PKGVER` and start
`FROM backend.ai-base:${PKGVER}`. Always build through bake: bake builds the
base as an in-run dependency of the service targets (through a named build
context), so the base never needs a pre-build or a push:

```sh
PYTHON_VERSION=<ver from pants.toml> \
PKGVER=$(python3 scripts/normalize-version.py "$(cat VERSION)") \
  docker buildx bake backend_ai-manager --set '*.platform=linux/arm64' --load
```

(Bake target names replace the `.` of the image name with `_`; the build
context is the repository root.)

**Run every `lablup/backend.ai-*` image in one deployment at the same version.**
The components exchange serialized messages over the shared Valkey event
bus, and the message schema evolves between minor releases. A mixed-version
fleet fails at runtime with deserialization errors (for example, a pre-26.8
subscriber crashes on the `triggered_user` metadata field added in 26.8).

## Infra images (not published)

Runtime helper images that the agent loads on demand from bundled archives.
They are not published to Docker Hub.

| Dockerfile | Role |
|---|---|
| `krunner-extractor.dockerfile` | Extracts kernel-runner archives during agent operation |
| `linuxkit-nsenter.dockerfile` | Namespace helper for LinuxKit-based Docker Desktop hosts |
| `socket-relay.dockerfile` | Relays the Docker socket for restricted mount scenarios |

## Deployment layout

A compose deployment needs, per service, a config file bind-mounted at the
path the image's default command reads:

| Service | Config mount target | Notes |
|---|---|---|
| manager | `/etc/backend.ai/manager.toml` | also mount `fixtures/` at `/app/fixtures` **read-write**: the manager RPC keypair (auto-generated at first start) and DB fixtures; and an `alembic.ini` at `/app/alembic.ini` read-only for `mgr schema` (see below) |
| agent | `/etc/backend.ai/agent.toml` | see the privilege and path-parity sections below |
| webserver | `/etc/backend.ai/webserver.conf` | note the `.conf` target name, not `.toml` |
| storage-proxy | `/etc/backend.ai/storage-proxy.toml` | to run unprivileged with the chown watcher, set the `user`/`group` knobs in `storage-proxy.toml` (the daemon drops privileges itself after starting as root). When the watcher is not used, compose `user:` works too: the DOCKER install mode runs it as the installing user this way. If TLS is enabled, mount the cert material read-only at the path `ssl-cert`/`ssl-privkey` point to |
| appproxy-coordinator | `/etc/backend.ai/proxy-coordinator.toml` | |
| appproxy-worker | `/etc/backend.ai/proxy-worker.toml` | one container per worker: each needs its own toml with a unique `authority`, protocol (`http`/`tcp`), `api_bind_addr` port and a non-overlapping `[proxy_worker.port_proxy] bind_port_range` (port-based frontends only), and the compose port mappings must match |

The images' **default commands** read the `/etc/backend.ai/*` targets. The
DOCKER install mode (see the reference compose file below) follows the same
convention and mounts each generated config read-only at its default-command
path.

Shared prerequisites:

| Item | Used by | Why |
|---|---|---|
| halfstack services (PostgreSQL, Valkey, etcd) | all | the reference definitions live in `docker-compose.halfstack-main.yml` |
| `supergraph.graphql` and a GraphQL gateway (for example, `ghcr.io/graphql-hive/gateway`) | GraphQL federation | the supergraph schema is generated per release (`scripts/generate-graphql-schema.sh`); the gateway composes manager subgraphs |
| RPC auth key distribution | manager, agent | the agent needs the manager's RPC **public** key to authenticate RPC calls: share the parity-mounted fixtures directory across nodes, or mount a common key directory at `/etc/backend.ai/keys:ro` |
| `wheelhouse/` mount at `/app/wheelhouse` | manager, agent | staging directory for extra plugin wheels (for example, accelerator plugins). The DOCKER install mode creates and mounts `<install-dir>/wheelhouse` read-write (installing from it unpacks the wheels in place). Nothing reads it by default. Set `allow = true` under `[wheelhouse]` in `manager.toml` or `agent.toml` to load its wheels at startup: the images run from `/app`, so the default `path` of `./wheelhouse` is this directory. Otherwise install with `docker exec <container> pip install /app/wheelhouse/*.whl` or build a derived image |

### Database schema

The image ships no `alembic.ini`, and `backend.ai mgr schema` takes the DB
URL from that file's `sqlalchemy.url`, not from `manager.toml`. Mount one
read-only at `/app/alembic.ini`: `/app` is the image `WORKDIR`, so the
default `-f alembic.ini` finds it. Start from
`configs/manager/halfstack.alembic.ini`, keep
`script_location = ai.backend.manager.models:alembic`, and set
`sqlalchemy.url` to the same database as `manager.toml` `[db]`.

| DB state | Command |
|---|---|
| fresh (empty) | `docker compose run --rm manager-cli backend.ai mgr schema oneshot -f /app/alembic.ini` |
| existing (after an upgrade) | `docker compose exec manager alembic upgrade head` |

The DOCKER install mode generates `<install-dir>/alembic.ini` and mounts it
on both `manager` and `manager-cli`.

## Container privileges

Most services run with compose defaults (bridge network, config file
bind-mounted read-only). Only the **agent** needs real host privileges; the
manager needs at most the Docker socket. Grant each item deliberately: together
they amount to root-equivalent control of the host.

| Requirement | manager | agent | Why |
|---|---|---|---|
| `network_mode: host` | optional | ✅ | Agent: kernel-agent ZMQ/service ports and agent RPC are advertised on host addresses; kernels spawned on the host network must reach them. Manager: convenience only; the bridge alternative works through the `announce-addr` / `announce-internal-addr` knobs |
| `privileged: true` | default | ✅ | Agent: container and device management against the host daemon; sysfs reads for metrics. The manager does not strictly need it (the Docker socket alone suffices for its conditional Docker use), but the DOCKER install mode's generated compose grants it by default. Remove the flag for a least-privilege deployment |
| `/var/run/docker.sock` bind mount | conditional | ✅ | DooD: containers are created by talking to the **host** Docker daemon. Manager: only when the `local` container registry is used |
| `pid: host` | none | ✅ | Host PID namespace visibility: the agent inspects and signals kernel processes by host PID |
| `cgroup: host` (host cgroup namespace) | none | ✅ | **Required, not optional**; see below |
| Host `/sys` visibility | none | ✅ | Container resource metrics are read from the host cgroupfs/sysfs (follows automatically from the host cgroup namespace) |
| GPU device reservation | none | ✅ (GPU nodes) | compose-native form: `deploy.resources.reservations.devices` with `driver: nvidia, count: all, capabilities: [gpu]` (requires the NVIDIA container toolkit on the host) |
| Path parity mounts | none | ✅ | See below |

### The agent cgroup-namespace trap

The agent's host-PID-to-container-PID translation
(`host_pid_to_container_pid` in `src/ai/backend/agent/utils.py`, through
`src/ai/backend/common/cgroup.py`) parses `/proc/<pid>/cgroup` and expects
**host-rooted** paths (`docker/<id>` or `system.slice/docker-<id>.scope`). It
reads hardcoded `/sys/fs/cgroup/...` paths, and the metrics path resolves the
cgroupfs mount point separately from `/proc/mounts`. In a private cgroup
namespace, sibling-container paths are not host-rooted and the mounted cgroupfs
is namespaced, so PID translation and sysfs metrics both break.

**On cgroup v2 hosts Docker defaults to a private cgroup namespace even for
`--privileged` containers**, so set `cgroup: host` (CLI: `--cgroupns=host`)
explicitly.

### Agent path parity

Docker resolves bind-mount *sources* in the **host** filesystem, so any
absolute path the containerized agent hands to the host daemon must exist at
the same absolute path on both sides. `agent.toml` sets the paths, and
**each one must be an absolute path**, bind-mounted at the identical location
on host and container:

The values below are the defaults the DOCKER install mode writes. All of them
sit under fixed system paths, so the install directory itself is never mounted
into a running service. A hand-rolled deployment may choose any absolute paths
as long as the parity rule holds.

| Config knob (`agent.toml`) | DOCKER-mode default | Used for |
|---|---|---|
| `[container] scratch-root` | `/var/lib/backend.ai/scratches` | Scratch roots of kernel containers |
| `[agent] mount-path` | `/vfroot/local` | Vfolder tree whose subdirectories become kernel bind-mount sources |
| `[agent] ipc-base-path` | `/tmp/backend.ai/ipc/agent` | IPC sockets between the agent and kernels |
| `[agent] var-base-path` | `/var/lib/backend.ai` | Plugin state bind-mounted into kernels (for example, accelerator hook caches); plugin dirs live as siblings of `scratches/`, `commit/`, and `krunner/` |
| `[agent] image-commit-path` | `/var/lib/backend.ai/commit` | Session image-commit tarballs written by the host daemon |
| env `BACKENDAI_KRUNNER_SHARED` | `/var/lib/backend.ai/krunner` | Kernel-runner files: the image entrypoint copies them here so the host daemon can mount them into kernels; the entrypoint **does not start** without a host-backed share |

With these defaults, three parity mounts cover everything on the agent:
`/var/lib/backend.ai` (which also backs the krunner share), `/tmp/backend.ai`
and `/vfroot/local`. The Docker daemon creates the missing host directories
on first start and they stay root-owned. That is fine: the agent runs as
root, and the installer chowns the storage-proxy's `/vfroot/local/volume1` to the
installing user.

Vfolder roots (for example, `/vfroot/local/volume1`) follow the same rule on the
**storage-proxy**: mount each volume at the identical absolute path on the host
and in the storage-proxy container, so the kernel bind-mount sources it reports
resolve on the host. The agent container itself does not need the vfroot mount
unless the agent performs the volume mounting
(`cohabiting-storage-proxy = false`). In that case its `mount-path` must be a
**shared-propagation** bind mount (`bind-propagation: rshared`) so host-side
mounts become visible inside the container. `scratch-type = "memory"` is
unsupported in the containerized agent because a tmpfs mounted inside the
container's namespace is invisible to the host daemon; use `hostdir`.

### Agent bind addresses

The bundled `agent.toml` pins both agent bind addresses to
`127.0.0.1`, which is correct for the DEVELOP and PACKAGE modes: there the agent,
the app-proxy workers and the published kernel ports all share the host
loopback. In this deployment the workers are **bridge** containers that cannot
reach it, so the DOCKER install mode rewrites both to the public-facing
address:

| Config knob (`agent.toml`) | DOCKER-mode value | Reaches |
|---|---|---|
| `[container] bind-host` | public-facing address | Host interface the kernel service ports are published on |
| `[agent] rpc-listen-addr.host` | public-facing address | Interface the agent's RPC listener binds, and the address it registers as its contact |

On loopback, kernel apps are unroutable from the proxy and the manager
records a loopback contact address for the agent. The rewrite applies to
DOCKER mode only; DEVELOP and PACKAGE keep the defaults, which do not expose these ports
off-host. Because these addresses now listen on a routable interface, firewall the kernel
port range and the agent RPC port if the host is exposed.

For a hand-rolled deployment, either edit those two lines
or set `BACKEND_BIND_HOST_OVERRIDE` / `BACKEND_AGENT_HOST_OVERRIDE` on the
agent container.

## Reference compose file

`docker-compose.monorepo.yml` at the repository root is a **partial, legacy
example**: it uses different image names, includes no agent or storage-proxy
and runs on a bridge network. The authoritative reference is the compose file
the **DOCKER install mode** of `backend.ai-installer` generates at
`<install-dir>/docker-compose.yaml`. It is rendered from the
`src/ai/backend/install/configs/docker-compose.services.yml` template; the
standard output name lets a bare `docker compose` in the install directory
address the deployment. Its contract:

- Every service reads its generated config from the image's default
  `/etc/backend.ai/*` path through a per-file read-only mount and runs the
  image's default command, the same convention as the deployment layout
  above.
- The installer merges the halfstack definition (PostgreSQL, Valkey, etcd and
  optional observability) into the generated file, so the whole deployment
  is one compose file and one compose project.
- Host networking is granted only to the manager, the agent and the
  `manager-cli` one-off tool. The other services join the halfstack's
  `half` bridge network with published ports and `depends_on` health gating.
  Their generated configs get the DB, etcd and apollo-router addresses
  rewritten to compose service DNS names (container-side ports). Valkey is
  addressed by the host public IP and published port everywhere, because both
  network profiles read the same address from the `[redis]` table of their
  generated configs. The manager
  API is rewritten to the host's public-facing address (the host-network
  manager binds 0.0.0.0), and bind addresses are forced to `0.0.0.0`, while
  announce and advertised addresses stay untouched.
- **No running service mounts the install directory.** The daemon-visible
  state lives under fixed system paths with host and container path parity:
  `/var/lib/backend.ai` and `/tmp/backend.ai` (agent), and `/vfroot/local`
  (agent and storage-proxy). Only `manager-cli`, the installer's one-off tool,
  mounts the install directory for fixture files. The manager exchanges
  the RPC keypair through `<install-dir>/fixtures` mounted at
  `/app/fixtures`, and the storage-proxy reads its TLS material from a
  read-only mount of `<install-dir>/configs/storage-proxy`.
- The storage-proxy runs as the **installing user** (compose `user:`),
  matching PACKAGE-mode file ownership. The installer chowns
  `/vfroot/local/volume1` to that user through a root one-off container.
- `/etc/machine-id` is passed through read-only to the manager and agent so
  anything that derives a stable host identity sees the host's, not the
  container's.
- All images are pinned to the installer's own version (the event-bus
  version-skew rule above).
- The compose project name is fixed (`backendai-services`) so reruns and
  operator commands always address the same deployment regardless of the
  install directory's name.
- One-off management commands run via `docker compose run` on a dedicated
  non-privileged `manager-cli` twin of the manager (no Docker socket, no
  restart policy; its `cli` profile keeps `up -d` from starting it).
- No agent-watcher container ships in this mode, and the app-proxy data plane
  runs as an `appproxy-worker` / `appproxy-worker-tcp` pair.

The fragment below reproduces the two elevated services. Replace `<version>`
with a tag from the tagging scheme above and `<install-dir>` with the install
target directory. The `cgroup:` key requires Docker Compose v2.15 or newer.

```yaml
name: backendai-services
services:
  manager:
    image: lablup/backend.ai-manager:<version>
    network_mode: host    # optional — bridge works via the announce-addr knobs
    privileged: true      # installer default; the socket alone suffices (see the matrix) — remove for least privilege
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock   # needed only when the `local` container registry is used
      - /etc/machine-id:/etc/machine-id:ro
      - <install-dir>/manager.toml:/etc/backend.ai/manager.toml:ro
      # read by `backend.ai mgr schema` (default `-f alembic.ini` in WORKDIR /app)
      - <install-dir>/alembic.ini:/app/alembic.ini:ro
      # the image entrypoint generates the RPC keypair here at first start
      - <install-dir>/fixtures:/app/fixtures
    restart: unless-stopped

  agent:
    image: lablup/backend.ai-agent:<version>
    network_mode: host
    privileged: true
    pid: host
    cgroup: host          # REQUIRED on cgroup v2 hosts; Docker defaults to private
    deploy:               # GPU nodes only (the installer currently rejects --accelerator
      resources:          # until the published images bundle the accelerator plugins)
        reservations:
          devices:
            - driver: nvidia
              count: all
              capabilities: [gpu]
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /etc/machine-id:/etc/machine-id:ro
      - <install-dir>/agent.toml:/etc/backend.ai/agent.toml:ro
      # path-parity mounts (host path == container path), created by the
      # Docker daemon on first start; /var/lib/backend.ai also backs the
      # krunner share the image entrypoint fills
      - /var/lib/backend.ai:/var/lib/backend.ai
      - /tmp/backend.ai:/tmp/backend.ai
      - /vfroot/local:/vfroot/local
    restart: unless-stopped
```

Bind mounts are fixed at container **creation**. After adding or changing
the parity mounts, recreate the container
(`docker compose up -d --force-recreate agent`): the entrypoint re-runs
on a plain restart, but the old container's mounts cannot change.
