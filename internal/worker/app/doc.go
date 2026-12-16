// Package app assembles the worker binary with the same skeleton as the manager:
// Options.Complete, New, Start, Stop and Main.
//
// The worker holds two lists, the reconcilers and the runtimes. New fills the reconcilers
// with the wake-up listener, the Reconciler and the wake-up sender (`wakeupSender`, which runs the
// `wakeup.Notifier` the stores of the Machines call after a commit), on which registerMachines registers the
// Machine of every entity whose table has state and desired_state, through the slots of
// machines.go (one file machine_<entity>.go each; an unbuilt slot registers nothing); the
// runtime is the copy of the old scheduling histories (historyimport.go), which runs once at start-up and ends. Start runs each one until Stop, with the worker as the actor of every change. When
// a loop fails, the others end and Done closes; Main then stops and exits with 1.
//
// It may import the implementation packages and internal/assembly. It does not import
// internal/manager or a service store.
package app
