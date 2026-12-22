// Package runtimevariant holds the types and the pure rules of the runtime variant and the
// runtime variant preset entities: the rows as the layers see them, the inputs of the
// operations and their checks (the value type, the version and the UI option of a preset
// included), the search inputs and the operations the gate decides. It does not open a
// transaction or run SQL. It imports internal/domain/{entity,query,patch,errcode,rbac, metricsendpoint} only.
package runtimevariant
