// Package sessiontemplate holds the types and the rules of the session template: the settings
// of a session create, kept to be used again. A template has one kernel group for each role,
// and each group has its environment, its resource slots and its mounts. It has the state
// ready or deleted and no desired state.
package sessiontemplate
