// Package lifecycle holds the delete lifetime the entities share: the desired state the
// API requests (ready, deleted, purged), the transition a request asks for and the table
// of which transition each current state allows. It does not open a transaction or run
// SQL. It imports internal/domain/{entity,errcode,rbac} only.
package lifecycle
