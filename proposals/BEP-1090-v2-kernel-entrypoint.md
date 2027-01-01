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

A static Go kernel entrypoint that stays resident in every kernel handles startup setup, app start and stop, and the commands of the kernel.

| Goal | Current | Done when | Issue |
|---|---|---|---|
| Kernel startup setup | Partly. uid, gid, bootstrap and readiness are there, without sshd (`internal/kernelentrypoint/app/`) | uid, gid, bootstrap and sshd start, then readiness is reported | BAI-1728 |
| App start and stop | Partly. The api records requests and Kubernetes delivers them over `pods/exec`, without delivery on bare-metal (`internal/store/api/session/apprequest.go`, `internal/runtime/kubernetes/appexec.go`) | An app start request starts the app; a dead app starts again on the next request | BAI-1728 |
| Commands of the kernel | The startup command and the command of the image run as children (`internal/kernelentrypoint/app/command.go`) | A command runs as a child process, and the exit code of a batch session or a replica sets the session result | BAI-1728 |
| Bare-metal and Kubernetes injection | Partly. Kubernetes injects into environments that set an entrypoint image, and there is no bare-metal runtime (`internal/runtime/kubernetes/pod.go`) | Kernels start on both runtimes with the same binary | BAI-1728 |

## Non-goals

- Code execution (ipykernel connection, kept variables, input wait, interrupt): a later phase.
- jail, ssh-agent: handled as follow-ups.
- Whether v2 keeps the code execution API: covered by BEP-1086.
- Autocompletion, OOM diagnostic logs: not kept in v2.
- App access and last access records: covered by BEP-1092.
- Accelerator device attachment: covered by BEP-1091.
- Injection through an image volume: handled later.

## Design

### Startup and lifetime

![Startup and lifetime of the kernel entrypoint](BEP-1090/entrypoint-flow.svg)

The kernel entrypoint is set as the container entrypoint, and a kernel that runs the image ENTRYPOINT and CMD passes that command as the arguments after `--`. It runs startup setup once as root, drops to the user uid, and stays resident until the container ends. It does not use the image's `useradd` or `su-exec`, and uses a shell of the image to run `bootstrap.sh`, the startup command, the ttyd terminal and service-def commands that run in a shell.

| Step | What it does |
|---|---|
| Startup setup | As root, checks the owner and mode of the mount targets (start is rejected on a difference, BEP-1099), prepares the user, Unix groups, additional gids and home, and takes the environment of the image `bootstrap.sh` |
| Privilege drop | Re-executes itself as the user uid and gid |
| Ready | Runs the user `bootstrap.sh`, starts sshd, opens the request socket and the readiness port, then reports ready |
| Resident | Handles app start and stop requests, runs the commands of the kernel |
| Exit | On SIGTERM, forwards the signal to children, cleans up and exits |

| Child process | Rule |
|---|---|
| All | Runs as a child of the kernel entrypoint; ended children are reaped (also as PID 1 on Kubernetes) |
| App | Started on a start request; waits until the port opens. The built-in ttyd runs the binary of the bundle, other apps run their command after the prepare actions of the service-def |
| Command of the kernel | A startup command runs with `/bin/sh -c` in `/home/work`, the image ENTRYPOINT and CMD run without a shell in the working directory of the image. With a startup command the command of the image does not run |
| Batch session | A startup command is required. When the command ends, the kernel entrypoint exits with the same code, and the container exit code sets the session to succeeded or failed |
| Replica of a deployment | Without a startup command (model definition) the command of the image runs, and the kernel entrypoint exits with the same code when it ends |
| Interactive session | Runs the startup command when there is one, else the command of the image when chosen at creation. The kernel stays after the command ends |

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

For app start and stop, the api records a request row of the main kernel, the worker delivers it to the kernel entrypoint, and the client reads the row by query polling. On Kubernetes the worker runs the `app start <name>` and `app stop <name>` commands in the Pod over `pods/exec` (BEP-1099); on bare metal the request goes through the api tunnel (BEP-1089), the agent gateway and the node agent to a unix socket bind-mounted per kernel. Requests on the socket are HTTP and JSON, and to match the older binary of running kernels, the `/v1` paths of the socket and the arguments, input and result JSON and exit codes of the `app` command stay compatible.

| Request | Content |
|---|---|
| App start | App name, arguments, environment. Succeeds when the port opens; a running app succeeds as is |
| App stop | App name. Succeeds for an app that is not running |
| App list | Running apps |

| Item | Rule |
|---|---|
| Authentication | File permissions on the socket. `pods/exec` of Kubernetes uses the permission of the ServiceAccount of the Manager worker (BEP-1099), and there is no Pod port or token |
| Arguments and environment | Passed on the standard input of `app start`, not on the command line |
| Failure | A failure of the app, an ended kernel and a kernel without the kernel entrypoint fail the request. A connection failure and a timeout are retried at growing intervals and fail after the limit |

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
- Kubernetes: Pods get an initContainer, an emptyDir and probes, and the `pods/exec` permission is needed.
- WebUI: starting an app becomes recording an intent and checking the state by polling.
- CLI, SDK: `session execute` does not work in the first release.
- Images: kernels start without Python, ipykernel, `su-exec` or `useradd`.

## Implementation Order

1. Kernel entrypoint (issue TBD): a static binary with startup setup, app start and stop, commands, child cleanup
2. Bare-metal injection (issue TBD): the node agent mounts the bundle and socket and delivers app requests
3. Kubernetes injection (issue TBD): the same binary starts in a Pod and the worker delivers app requests over `pods/exec`

## References

- BEP-1084 v2 Architecture, BEP-1086 v2 API, BEP-1087 v2 Worker
- BEP-1089 v2 Gateway and Node Agent Contract, BEP-1091 v2 Accelerator Plugins, BEP-1092 v2 App Access
- BEP-1099 v2 Kubernetes Runtime
- The main kernel runner: `src/ai/backend/kernel/`, `src/ai/backend/runner/`
