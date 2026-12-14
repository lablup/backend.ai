// Package history writes and reads the rows of transition_history, the history every
// entity and field shares (BEP-1095). A store calls it with the transaction of the
// operation, so the history row commits with the change it records. It imports internal/store/common/db and
// internal/domain.
package history
