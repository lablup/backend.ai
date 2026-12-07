# domain/requestctx: Guardrails

- The request id and the client address of a request travel in the context. `api/middleware` puts them in (`RequestID`, `ClientIP`); the audit record of a write reads them. A request that did not pass the middleware has neither, and a write on it fails (`store/postgres/service/AGENTS.md`).
- `RequestIDFrom` and `ClientIPFrom` return a bool: an empty request id and an invalid address are "not set".
- The package depends on the standard library only, so the middleware and the store import it without importing each other.
- `WithWritePositions` and `WritePositionsFrom` carry the user and permission write positions (BEP-1094). The positions middleware puts them in after authentication; a read declared `ReadStandby` or `ReadStandbyPermissionOnly` with none in the context runs on the primary (`store/postgres/AGENTS.md`, "Read targets").
