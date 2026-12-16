// Package deploymentrevisionpreset holds the types and the pure rules of the deployment
// revision preset entity: the row as the layers see it, the inputs of the operations and their
// checks, the search input and the operations the gate decides. It does not open a transaction
// or run SQL. It imports internal/domain/{entity,query,patch,errcode,rbac} only.
package deploymentrevisionpreset
