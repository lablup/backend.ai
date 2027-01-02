package logquery

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// What a plugin makes of the text of its store and of a client, so that it names no entity.

// SetIDs sets the ids of l from their text in a store. A text that is no id leaves the zero ID.
func (l *Line) SetIDs(session, kernel string) {
	if id, err := entity.ParseID[entity.SessionKind](session); err == nil {
		l.SessionID = id
	}
	if id, err := entity.ParseFieldID[entity.KernelKind](kernel); err == nil {
		l.KernelID = id
	}
}

// SetReplica sets the ids of the replica of l from their text in a store. A group that is no id
// leaves the zero ID.
func (l *Line) SetReplica(group, runtime string) {
	if id, err := entity.ParseID[replicagroup.ReplicaGroupKind](group); err == nil {
		l.ReplicaGroupID = id
	}
	l.RuntimeID = runtime
}

// InvalidPosition is the error of a Position a plugin cannot read (400). cause may be nil.
func InvalidPosition(cause error) error {
	return storeError(errcode.InvalidInput).WithMsg("the cursor is not valid").Wrap(cause)
}

// InvalidLimit is the error of a Query with a Limit below 1, which the server built wrong (500).
func InvalidLimit(limit int) error {
	return storeError(errcode.Internal).Wrap(fmt.Errorf("the limit of the query is %d", limit))
}
