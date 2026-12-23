# store/api/fairshare: Guardrails

The fair share of a domain, a project and a user in a resource group is a field of the resource group. One package holds the three kinds: `Store.Domains()`, `Projects()` and `Users()`.

| Part | Rule |
|---|---|
| Gate | The resource group gates every operation: READ for `ScopedSearch` and `BulkGet`, UPDATE for `Upsert` and `AtomicBulkUpsert` (`fairshare.*Operation`). `GlobalSearch` is the global read and returns the rows that exist |
| Defaults | `ScopedSearch` and `BulkGet` list the targets (every domain, every project, the members of every project) with a LEFT JOIN of the fair share table |
| Defaults of a missing row | No weight, the weight of the scheduling profile of the resource group as the effective weight, and the default snapshot |
| Scoped filter | `fairshare.Select*` filters, orders and pages the targets in memory; the narrowing in `targets` only reduces what is read |
| Global filter | `search.Spec` has no column of a joined table, so the `domainId` filter of a project is resolved to project ids (`ListProjectsOfDomains`) |
| Upsert | A target that does not exist is `NotFound`; a user who is not a member of the project is `InvalidInput`. `AtomicBulkUpsert` is one transaction |
| Order index | The global order by `created_at` or `fair_share_factor` has the index `(created_at, id)` or `(fair_share_factor, id)` on each of the three tables. `TestGlobalOrdersHaveAnIndex` checks them with `searchtest.CheckOrderIndexes` |
