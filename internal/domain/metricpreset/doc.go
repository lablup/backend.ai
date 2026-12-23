// Package metricpreset holds the types and the pure rules of the metric preset: the row as the
// layers see it, the inputs of the operations and their checks (the template included), the
// conditions of a run for a deployment, the search input and the operations. It does not open a
// transaction or run SQL. It imports internal/domain/{entity,query,patch,errcode,rbac} only.
package metricpreset
