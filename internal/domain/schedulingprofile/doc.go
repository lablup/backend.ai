// Package schedulingprofile holds the types and the pure rules of the scheduling profile
// entity: the row as the layers see it, the inputs of the operations and their checks, the
// kinds of the scheduler and the agent selector (entity extensions, BEP-1096), the search and
// aggregate input and the operations the gate decides. It does not open a transaction or run
// SQL. It imports internal/domain/{entity,entityext,query,patch,errcode,rbac} only.
package schedulingprofile
