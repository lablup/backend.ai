# Manager Services layer: Guardrails

> For implementation patterns, see the `/service-guide` skill.

## Directory structure (per domain)

Per domain: `services/{domain}/types.py`, `service.py`, `processors.py`,
and `actions/{base,{operation}}.py`: one file per operation under `actions/`.

`services/ops/` is not a domain: it holds the generic services for the standard six.
An operation whose service method would only forward a repository spec writes no
`service.py` method at all: its action mixes in an `actions/v2/ops/` base and wires
straight to the generic service. Write a domain service method the moment the operation
grows a branch; the generic services take no hook or callback that could hide a branch.

## Action rules

- Family selection (the five shapes) and the gate/wiring rules are owned by
  `actions/AGENTS.md`. The per-entity_type judgment (entity/field/global/scope)
  and its tables live in `KNOWLEDGE.md`.
- Action and ActionResult MUST be `@dataclass(frozen=True)` (flake8 `BAI102`, on or off in `tools/flake8-plugins/README.md`).
- Exactly one `Action` + `ActionResult` pair per action file (flake8 `BAI103`, on or off in `tools/flake8-plugins/README.md`).
- Every concrete Action MUST override `entity_id()` and `operation_type()`.
- v2 actions declare `action_name()`, recorded on audit rows: `<verb>_<entity>` in
  lowercase snake_case (plural entity for searches, for example `search_resource_slot_types`),
  prefixed by the shape where one applies (see Naming). Do not derive it
  from the class name: a rename must not split the audit history. The
  `(entity_type, operation_type, action_name)` triple must be unique
  (`tests/unit/manager/actions/test_registry_catalog.py`).

## Naming

- The `global` and `public` shapes carry that name as a prefix on the action class,
  the `action_name()` and the processor field:
  `GlobalSearchErrorLogsAction` / `global_search_error_logs` / `global_search`.
- Every other operation takes no prefix.
- A lookup does not carry its key in its own name, because one lookup may come to
  accept several: `LookupRuntimeVariantAction` / `lookup_runtime_variant`, never
  `by_name`. The `LookupKey` subclass and its `kind()` name the key instead.
- A scope operation's name never states the caller's relation to that scope. No `my`,
  `own`, `for_current_user`. The scope is an argument and the adapter decides what goes
  in it (the caller themselves or a target an admin named), one action either way:
  `SearchKeypairResourcePoliciesAction(items=[...])`, never
  `SearchMyKeypairResourcePolicyAction()`.
- For the same reason a domain writes no separate action for reading one's own. That is
  a call with the current user in the scope argument.

## Service method rules

- Criteria for keeping a service method: keep it (and migrate only the action
  bases to v2) when any of the following is present:
  - branching or validation logic (beyond what a 1-2 line action validator absorbs)
  - orchestration across multiple repositories
  - external-system calls (agent RPC, watcher/app proxy HTTP, valkey, etcd, storage proxy, ...)
  - verbs outside the standard six operations
- Check demotion before deciding to keep: when a lookup split, an action
  validator, or a `to_data()` conversion removes the logic, the operation is a
  pass-through. Tool mapping: `KNOWLEDGE.md`.
- Calling multiple repositories from a single service method is discouraged: fix it if the transaction is not guaranteed.
  However, when it is entangled with another layer, the service method may perform some other action and then call a repository.
- Service methods must not create DB sessions/transactions: delegate to the repository.
- Each method takes an Action and returns an ActionResult: no other return type is allowed.
- A result never carries a virtual entity id. It names a graph node, not an entity;
  a result names entities as `EntityIdentifier`s.

## Processor rules

- Wrap every service method in an `ActionProcessor`. Do not expose raw service methods to handlers.
- Framework-level rules (v2 bases, `ProcessorGroup` wiring, gates, registry test) live in `actions/AGENTS.md`.
- `Processors.__init__` takes its `ProcessorGroup`s first and the service after them.
  Several groups are listed together, before the service.
- Do not transcribe a domain's processor composition into `KNOWLEDGE.md` as a table.
  `backend.ai mgr ops list --concern <name>` returns the entity type, shape, operation,
  gate and backing.
- Write only what that command cannot return: the processor field names, the failure
  mode (atomic / partial bulk), what the operation is authorized against, and why each
  shape was chosen.
- A domain whose composition changes and has no `KNOWLEDGE.md` yet gets one, following
  the `/knowledge` skill's schema. Record what the shapes are and why the surprising
  ones were chosen, not the wiring, which the code already shows.

## What belongs here

- Domain validation and business rules.
- Orchestration across multiple repositories (exceptional, and requires justification).

## What does not belong here

- SQL queries or ORM operations: do not import `sqlalchemy`.
- `manager.dto` imports.
- HTTP request/response handling.
- Direct DB session creation (`begin_session()` / `begin_readonly_session()`).
- Validation between the fields of one request. The request DTO does it (the "Validation" section of `src/ai/backend/common/dto/manager/v2/AGENTS.md`).
