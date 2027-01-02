# domain/requestctx: Guardrails

- The request id and the client address of a request travel in the context. `api/middleware` puts them in (`RequestID`, `ClientIP`); the audit record of a write reads them. A request that did not pass the middleware has neither, and a write on it fails (`store/api/pipeline/KNOWLEDGE.md`).
- `RequestIDFrom` and `ClientIPFrom` return a bool: an empty request id and an invalid address are "not set".
- The package depends on the standard library, `domain/entity` and `domain/rbac` only, so the middleware and the store import it without importing each other.
- `WithActor` and `ActorFrom` carry the actor.
  - `UserActor(requester, actedAs)` holds the user who sent the request and the user it runs as, each an `ActorUser` (id, system role, domain). `WorkerActor()` is the worker.
  - `ActingUser` returns the user it runs as and is false for no actor, the worker or no role; the gate decides for that user.
  - `api/middleware.Authenticate` puts in the authenticated user as both; `worker/app` puts in the worker before it starts.
  - `api/middleware.ActAs` changes the user it runs as to the one of `X-BackendAI-Act-As`, for a login session of a superadmin.
  - `ActsAsAnother` is true when the user who sent the request is not the user it runs as.
  - `Actor.Method` is how the requester was authenticated (`AuthMethod`). Every path that authenticates a user sets it; the zero value is rejected by an operation that asks for a method.
  - `store/common/history` fails a write whose context has no actor.
- `WithWritePositions` and `WritePositionsFrom` carry the user and permission write positions (BEP-1094). The positions middleware puts them in after authentication.
- A read declared `ReadStandby` or `ReadStandbyPermissionOnly` with no positions in the context runs on the primary (`store/common/db/AGENTS.md`, "Read targets").
