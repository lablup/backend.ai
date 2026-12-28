// Package resourceopts holds the size and resource option rules that the session create, the
// deployment revision and the revision preset share, the rule of a required slot requested
// as 0 (RequiredSlotRefusal), judged over the slots of one kernel, and the rule of the
// environment variable names a kernel takes (EnvironNameRefusal), which the deployments,
// revision presets, deployment recipes and the Kubernetes runtime share. It is a shared package
// of `domain`: the entity packages import it.
package resourceopts
