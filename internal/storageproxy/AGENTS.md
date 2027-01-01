# internal/storageproxy: Guardrails

> Layer figures: [Storage Proxy](../../docs/architecture/code/storage-proxy.svg). Background: `KNOWLEDGE.md`.

| Package | Does | Does not | Defines |
|---|---|---|---|
| `storageproxy/app`, `server`, `clientserver`, `executor`, `volume` | the two binaries of BEP-1100 (`storageproxy/app/doc.go`) | open a database connection, import a store, or start a goroutine outside `app` | `volume.Backend` (a CephFS or other backend implements it) |

- The Storage Proxy api writes `.bai/requests/` and reads the state files and the heartbeat. It never holds a worker key.
- The Storage Proxy worker has no listening port.
- Every path of a volume goes through `os.Root`. A client path is opened by `volume.Tree` (openat), which follows no link.
- The two listeners (`storageproxy/server` for the Manager worker, `storageproxy/clientserver` for clients) serve none of each other's paths.
- The file token claims, their signature and verification are `domain/vfolder`.
- `worker/app` injects `worker/storageproxyclient` into the vfolder Machine, which defines the `StorageProxy` interface it uses.
