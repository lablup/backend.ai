package environment

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
)

// ChangeSink receives the change hints of the environments. A call returns at once.
type ChangeSink interface {
	// Changed tells that the objects of one target changed.
	Changed(c executionenvironment.Change)
	// Resynced tells that every target of env may have changed: its cache was just filled.
	Resynced(env entity.ExecutionEnvironmentID)
}

// ChangeSource is implemented by a Watcher that tells what changes in its environment.
type ChangeSource interface {
	// Notify sets the functions the Routine of the Watcher calls; both return at once. changed
	// takes the target of a change, and resynced follows each time the cache is filled, from
	// which Synced is true. Call it before Routine runs.
	Notify(changed func(entity.RuntimeID), resynced func())
}

// listen passes the changes of env to sink, when env tells them and sink is set.
func listen(env Environment, id entity.ExecutionEnvironmentID, sink ChangeSink) {
	src, ok := env.(ChangeSource)
	if !ok || sink == nil {
		return
	}
	src.Notify(
		func(target entity.RuntimeID) {
			sink.Changed(executionenvironment.Change{Environment: id, Target: target})
		},
		func() { sink.Resynced(id) },
	)
}
