package entityextstore

import (
	"time"

	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// Channel is the NOTIFY channel of the change of an enabled state. The payload is an
// entityext.Kind.
const Channel = "entity_extensions"

// NewNotifier returns the notifier of the states: a store/common/wakeup notifier on Channel.
// The store marks the kind of a change with NotifyPayload, and Run sends the marks every
// interval (zero means 50ms) on db, the primary pool. A notification is a hint: the
// periodic reload of the Listener is the guarantee.
func NewNotifier(db wakeup.DB, interval time.Duration) (*wakeup.Notifier, error) {
	return wakeup.New(db, wakeup.Options{Channel: Channel, Interval: interval})
}
