// Package workerartifactrevision is the store of the artifact revision Machine. A Rule of
// artifactrevision.Rules selects the revisions of a transition (Candidates) and applies it
// (Apply): the row is locked, the condition is read again under the lock, the change is
// written with its history row, and the storage operation the transition names is registered
// in runtime_objects.
package workerartifactrevision
