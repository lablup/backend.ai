// Package app assembles the worker binary with the same skeleton as the manager:
// Options.Complete, New, Start, Stop and Main.
//
// The worker holds two lists, the reconcilers and the runtimes. Both are empty now;
// New fills them and Start runs each one until Stop. It may import the
// implementation packages and internal/assembly. It does not import internal/manager
// or a service store.
package app
