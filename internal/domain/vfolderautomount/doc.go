// Package vfolderautomount holds the types and the pure rules of the vfolder auto mount: the
// row as the layers see it, its two states, the inputs of the operations and their checks,
// the search input and the operations the gate decides. It does not open a transaction or run
// SQL. It imports internal/domain/{entity,query,patch,errcode,rbac,lifecycle} only.
package vfolderautomount
