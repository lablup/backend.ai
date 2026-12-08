# DTO v2: Guardrails

## Single Source of Truth

The DTOs in this package are the schema shared by the GraphQL (Strawberry) and REST v2 APIs.
Field names, enum values, and structure must remain stable: both APIs depend on them.
A breaking change here requires a coordinated update of the GraphQL types and the REST v2 handlers.

## Naming

- Input (request): `Create{Entity}Input`, `Update{Entity}Input`, `Delete{Entity}Input`, `Purge{Entity}Input`
- Node (response): `{Entity}Node`, nested submodels: `{Entity}{Group}Info`
- Payload (mutation result): `Create{Entity}Payload`, `Update{Entity}Payload`, `Delete{Entity}Payload`, `Purge{Entity}Payload`

## File structure

Per domain: `v2/{domain}/types.py`, `request.py`, `response.py`, `__init__.py`

- `types.py` - re-exports domain enums from `common/data/` plus DTO-specific enums (sort fields, direction) and
  nested submodel definitions (for example, `PermissionSummary`)
- `request.py` - Input models (mapped 1:1 to GraphQL `@strawberry.input` types)
- `response.py` - Node models (entity representation) and Payload models (mutation results)
- `__init__.py` - avoid re-exports where possible and import modules directly. Use re-exports only when splitting an
  existing single file into a package makes compatibility hard, and afterward avoid re-exports where possible.

## Base classes

- Input models: inherit from `BaseRequestModel` (`ai.backend.common.api_handlers`)
- Node/Payload models: inherit from `BaseResponseModel` (`ai.backend.common.api_handlers`)

## Nesting

- Group semantically related fields into submodels (for example, `UserBasicInfo`, `UserSecurityInfo`).
- Use a flat structure only when there are fewer than 5 fields and no logical grouping.
- Nested submodels must also inherit from `BaseResponseModel` (flake8 `BAI202`, on or off in `tools/flake8-plugins/README.md`).
- Avoid nesting deeper than 2 levels to keep serialization predictable.

## Validation

- Use `Field()` constraints: `min_length`, `max_length`, `ge`, `le`, `pattern`.
- Use `field_validator` for the format of one field (for example, stripping whitespace, verifying non-empty after strip).
- Use `model_validator(mode="after")` for validation between the fields of one request.
- Update fields follow the "Update" section of `src/ai/backend/common/dto/AGENTS.md`: `X | None | Unset = Field(default=UNSET)`.

## Conversion

- DTOs are pure data structures: no conversion logic inside DTOs (flake8 `BAI203`, on or off in `tools/flake8-plugins/README.md`).
- Domain Data type → DTO conversion happens in the Adapter layer (`manager/api/adapters/{domain}.py`).
- Do not import DB models or domain Data types directly in DTO modules.
