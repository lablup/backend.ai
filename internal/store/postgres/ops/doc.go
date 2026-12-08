// Package ops holds the write functions an entity store runs in its transaction and the spec
// interfaces an entity declares for them. A spec says what to write (the insert, the
// update, the delete, the checks and the scopes); the function in this package runs the
// steps in a fixed order and writes the permission graph rows through package graph.
//
// The specs are separate families with no common parent, so a spec of one family does
// not compile in the function of another. This package decides no permission and records
// no audit entry or history: the caller does that around these functions. The one exception
// is the optional Recorder of a creator, which Create and CreateWithRoles call after the
// graph rows are written.
//
// It is used by the store of the API server and by the store of the worker, so it lives
// outside service/. It imports internal/store/postgres/graph and internal/domain.
package ops
