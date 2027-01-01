# internal/api: Guardrails

> Layer figures: [entry](../../docs/architecture/code/entry.svg), [operation](../../docs/architecture/code/operation.svg), [shared](../../docs/architecture/code/shared.svg), [Storage Proxy](../../docs/architecture/code/storage-proxy.svg). Schema rules: [`../../api/AGENTS.md`](../../api/AGENTS.md).

| Package | Does | Does not | Defines |
|---|---|---|---|
| `api/middleware` | request id, client address, log, panic recovery, authentication that puts `requestctx.Actor` in the context, the act-as header (`ActAs`), then the write positions of the acting user (`WritePositions`) | decide an operation | none |
| `api/rest/<tag>`, `api/graphql` (`resolver`, `scalar`), `api/{httpctx,compat,pageinput,restfilter,validate}`, `api/rest/problem` | convert types, check the input, map `errcode` to a response | check permission, write SQL, hold a business rule | the operation interfaces it calls |
| `api/<entity>api` | defines the operations of one entity and their ports | import anything of the module outside this layer but `domain` and the shared api packages | the interfaces of its operations (implemented by `store/api/<entity>`) |
| `api/storageproxy`, `api/storageproxy/clientfiles` | convert the generated request body to `domain/storageproxy` types; `clientfiles` is the generated server of the client file requests | check the HMAC (it has no key), hold a business rule | none |

- `api/httpctx` holds the cookies and the raw query and form of a REST handler.
- The api code converts generated types and `domain` types, converts page arguments and checks the `validate` tags of the input.
- The store implements the interfaces of the operations that api calls.
