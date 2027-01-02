// Package releasedreplicagroupjob deletes the replica groups that ended from their execution
// environments: those of a terminating group, of one a force ended at once and of one with no
// revision to run (a first deployment that rolled back).
//
// A group is deleted, and deleted again once twice the call timeout passed since that and since
// its last apply, so that an apply that arrived late is deleted too. Its mark ends only when
// the environment then reports it absent and a read of the environment itself
// (`ConfirmAbsentGroup`) finds nothing of it. A read that fails is tried again.
//
// The state and the mark of a group are read again right before its calls, and a group in use
// again is left alone.
package releasedreplicagroupjob
