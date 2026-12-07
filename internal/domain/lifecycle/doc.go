// Package lifecycle holds the delete lifetime the entities share: the state the API
// changes on a soft delete and a restore (ready, deleted, purging), the purge request the
// API writes to desired_state, and the conflicts a request on a purge requested entity
// answers. It does not open a transaction or run SQL. It imports internal/domain/{entity,errcode}
// only.
package lifecycle
