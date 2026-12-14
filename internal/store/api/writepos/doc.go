// Package writepos records the WAL position of a committed write and reads it back
// (BEP-1094). A position is stored per user (user_write_positions) and one for the
// permission changes (permission_write_position); the server compares them with the
// replay position of the standby to choose where a read runs. It imports
// internal/store/common/db and internal/domain.
package writepos
