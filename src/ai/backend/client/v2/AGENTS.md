# Client SDK v2: Guardrails

## Architecture

```
CLI v2 → SDK v2 (domains_v2/) → REST v2 API (/v2/...)
```

Place SDK v2 domain clients in `client/v2/domains_v2/{entity}.py`.
Each client class inherits from `BaseDomainClient` and uses `self._client.typed_request()`.

SDK v2 does not import `client.cli`, `client.func`, `client.session` or `client.output`.

## Naming conventions

- admin methods: `admin_search()`, `admin_create()`, `admin_update()`, `admin_delete()`, `admin_purge()`
- scoped search methods: currently `{scope}_search()`, for example `project_search(project_id, request)`, `domain_search(domain_name, request)`.
  The unification direction under consideration lives in `KNOWLEDGE.md`.
- self-service methods: `my_search()`, `my_issue()`, mapped to `/v2/{entity}/my/{operation}`
- user-facing methods: `get()`, `enqueue()`

**scoped search URL pattern:**
- The SDK method calls `POST /v2/{entity}/{scope_type}/{scope_id}/search`.
- For example, `f"{_PATH}/projects/{project_id}/search"` (not `f"{_PATH}/search-by-project/{id}"`)
- Do not use the `search-by-{scope}` URL pattern.

## typed_request pattern

```python
async def admin_create(self, request: CreateFooInput) -> FooPayload:
    return await self._client.typed_request(
        "POST",
        _PATH,
        request=request,
        response_model=FooPayload,
    )
```

- Request/response models come from `common/dto/manager/v2/{entity}/`.
- HTTP methods: POST (create/search/delete/purge), GET (get), PATCH (update).

## Adding a new entity

1. Create `domains_v2/{entity}.py` holding the domain client class
2. Register it in `v2_registry.py` with `@cached_property`
