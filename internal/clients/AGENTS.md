# Clients of outside systems: Guardrails

> Structure and package list: `proposals/BEP-1107-v2-code-layers.md`.
> Layer figures: [implementation](../../docs/architecture/code/implementation.svg).

- `clients/<system>` only sends a request and receives the response.
- `clients` imports `domain`, `routine` and call libraries. It does not import store, the operation layers (`api/<entity>api`, `worker/machines`, `worker/periodic`) or a DB driver.
  - The `devflow` analyzer `layerimport` checks the imports of the module.
  - It follows the lines of the code structure figures (`docs/architecture/code/`).
  - The `depguard` rule `clients` checks the DB driver.
- `clients/kubernetes` is for the worker only. A package of the API server does not import it (`layerimport`).
- The operation layer defines the port that calls a client. `domain` does not define it.
- The IdP HTTP of auth is called through the `Env` of BEP-1101 and does not go in `clients`.
