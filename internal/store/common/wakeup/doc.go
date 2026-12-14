// Package wakeup sends the wake-up notification of the API server: after a write commits
// that a reconciler has to act on, the server runs NOTIFY on Channel with the entity type
// as the payload. A notification is a hint; the periodic check of the reconciler is the
// guarantee, so a lost one only delays the work. It imports internal/domain/entity.
package wakeup
