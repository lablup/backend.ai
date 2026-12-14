// Package runtimeobject reads and writes the observation tables of the external execution
// environments, runtime_objects and runtime_observations (BEP-1087, "Observation table"). The
// worker and the API server both call it with the transaction of their operation, so a write
// commits with the change it belongs to. It imports internal/store/common/db and
// internal/domain.
package runtimeobject
