---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-02
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Kernel Entrypoint

## Goals

A static Go kernel entrypoint that stays resident in every kernel handles startup setup, app start and stop, and batch and model service commands.

| Goal | Current | Done when | Issue |
|---|---|---|---|
| Kernel startup setup | No kernel entrypoint (`cmd/` has only `doc.go`) | uid, gid, bootstrap, sshd and ttyd start, then readiness is reported | BAI-1728 |
| App start and stop | No app start request path (`cmd/` has only `doc.go`) | An app start request starts the app; a dead app starts again on the next request | BAI-1728 |
| Batch and model service commands | No code runs commands (`cmd/` has only `doc.go`) | A command runs as a child process and its exit code sets the session result | BAI-1728 |
| Bare-metal and Kubernetes injection | No injection path (`internal/` has only `doc.go`, `dbtest`, `example`) | Kernels start on both runtimes with the same binary | BAI-1728 |

## Non-goals

- Code execution (ipykernel connection, kept variables, input wait, interrupt): a later phase.
- Whether v2 keeps the code execution API: covered by BEP-1086.
- Autocompletion, OOM diagnostic logs: not kept in v2.
- App access and last access records: covered by BEP-1092.
- Accelerator device attachment: covered by BEP-1091.
- Injection through an image volume: handled later.

## Design

### Startup and lifetime

![Startup and lifetime of the kernel entrypoint](BEP-1090/entrypoint-flow.svg)

The kernel entrypoint is set as the container entrypoint and takes the image ENTRYPOINT and CMD as arguments. It runs startup setup once as root, drops to the user uid, and stays resident until the container ends. It does not use the image's `useradd` or `su-exec`, and uses a shell only when the image has a `bootstrap.sh`.

| Step | What it does |
|---|---|
| Startup setup | As root, prepares the user, Unix groups, additional gids, home and ssh-agent, and takes the environment of the image `bootstrap.sh` |
| Privilege drop | Re-executes itself as the user uid and gid |
| Ready | Runs the user `bootstrap.sh`, starts sshd and ttyd, opens the request socket, then reports ready |
| Resident | Handles app start and stop requests, runs batch and model service commands |
| Exit | On SIGTERM, forwards the signal to children, cleans up and exits |

| Child process | Rule |
|---|---|
| All | Runs as a child of the kernel entrypoint inside jail; ended children are reaped (also as PID 1 on Kubernetes) |
| App | Started after the service-def prestart actions; waits until the port opens |
| Batch command | When it ends, the kernel entrypoint exits with the same code, and the container exit code is the session result |
| Model service command | Runs the start command of the model definition, or the command of the image without one |

### Injection

![Injection of the kernel entrypoint](BEP-1090/injection.svg)

The kernel entrypoint and the intrinsic app binaries (ttyd, dropbear, sftp-server) ship as a bundle of static binaries, mounted read-only. A kernel starts even when the image has no Python or ipykernel.

| Environment | Method |
|---|---|
| Bare metal | The node agent bind-mounts the bundle directory read-only and sets the entrypoint at container creation |
| Kubernetes | An initContainer copies the bundle to an emptyDir and the Pod command calls the kernel entrypoint |

Rejected: a sidecar. A separate rootfs cannot start apps and commands with the user image's files and libraries, and bare metal would get one more container per kernel.

Rejected: an entrypoint that runs only at startup and execs the user command. No process would remain in the container to start apps on request and see children exit.

### Request path

![App start request path](BEP-1090/request-path.svg)

For app start and stop, the api records the intent and the worker delivers it to the kernel entrypoint through the api tunnel (BEP-1089); the result is recorded by reports and the client receives it by query polling. On bare metal the request goes through the agent gateway and the node agent to a unix socket bind-mounted per kernel; on Kubernetes the cluster gateway delivers it to a Pod port with a token. Requests are HTTP and JSON, and the contract version in the path keeps running kernels with an older binary compatible.

| Request | Content |
|---|---|
| App start | App name, arguments, environment. Succeeds when the port opens; a running app succeeds as is |
| App stop | App name. Succeeds for an app that is not running |
| App list | Running apps |
| Status | Readiness, contract version |

| Item | Rule |
|---|---|
| Authentication | Socket file permissions on bare metal, a token set at kernel creation on Kubernetes |
| Failure | When the kernel entrypoint cannot be reached, the app start is reported as failed |

Rejected: the api delivers the request within the API request. This breaks the BEP-1086 rule of no external calls within a request.

Rejected: the kernel entrypoint opens the app port, starts the app on the first connection and relays it. App traffic would pass through the kernel entrypoint.

Rejected: starting every app at kernel start. Unused apps take resources, and the arguments and environment of a start request are lost.

### Roles moved out

![Roles handled outside the kernel entrypoint](BEP-1090/moved-roles.svg)

Other components take these roles of the main kernel runner, and the kernel entrypoint does not see app traffic or connections.

| Role | Handled by |
|---|---|
| Activity reports, last access | Envoy access records (BEP-1092) |
| File listing and transfer | Storage Proxy |
| Process watch, OOM | Container runtime and node agent, kubelet events on Kubernetes |
| Model service health | readinessProbe on Kubernetes, the node agent's HTTP probe on bare metal |
| Code execution | The kernel entrypoint connects to ipykernel in a later phase |

## Impact

- Node agent: container creation adds the bundle mount, the entrypoint and a per-kernel request socket.
- Kubernetes: Pods get an initContainer, an emptyDir, and a kernel entrypoint port and token.
- WebUI: starting an app becomes recording an intent and checking the state by polling.
- CLI, SDK: `session execute` does not work in the first release.
- Images: kernels start without Python, ipykernel, `su-exec` or `useradd`.

## Implementation Order

1. Kernel entrypoint (issue TBD): a static binary with startup setup, app start and stop, commands, child cleanup
2. Bare-metal injection (issue TBD): the node agent mounts the bundle and socket and delivers app requests
3. Kubernetes injection (issue TBD): the same binary starts in a Pod and the cluster gateway delivers requests

## References

- BEP-1084 v2 Architecture, BEP-1086 v2 API, BEP-1087 v2 Worker
- BEP-1089 v2 Gateway and Node Agent Contract, BEP-1091 v2 Accelerator Plugins, BEP-1092 v2 App Access
- The main kernel runner: `src/ai/backend/kernel/`, `src/ai/backend/runner/`
