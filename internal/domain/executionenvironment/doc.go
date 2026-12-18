// Package executionenvironment holds the types and the pure rules of the execution environment
// entity (BEP-1099): the row as the layers see it, the kinds, the inputs of the operations and
// their checks, the search input and the operations the gate decides. The row names the
// credential that holds the token of the cluster and never holds the token. Settings are the GPU
// and Pod settings of the Kubernetes runtime, checked by the rules of the runtime Options. It does not open a
// transaction or run SQL. It imports internal/domain/{entity,query,patch,errcode,rbac,worker} only.
package executionenvironment
