// Package releasedreplicagroupjob deletes the replica groups that ended from their execution
// environments: those of a terminating group and of one a force ended at once.
//
// A group is deleted, and deleted again once twice the call timeout passed since that and since
// its last apply, so that an apply that arrived late is deleted too. Its mark ends only when
// the environment then reports it absent.
package releasedreplicagroupjob
