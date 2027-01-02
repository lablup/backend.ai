package reconcile

import "github.com/lablup/backend.ai/internal/domain/entity"

// Touch makes each Action of the type of an id ask for the target again at once: it changed
// outside the database, such as in an execution environment. It returns at once and does
// nothing before Run, for a type with no Machine and for a Machine whose lease another server
// holds. A target within its Backoff is not asked for: the first scan after the Backoff does.
func (w *Worker) Touch(ids ...entity.RuntimeID) {
	for _, id := range ids {
		for _, s := range w.sessionsOf(id.Type) {
			s.touch(id)
		}
	}
}

// TouchType is Touch for every target of the type t.
func (w *Worker) TouchType(t entity.Type) {
	for _, s := range w.sessionsOf(t) {
		s.touchAll()
	}
}

func (w *Worker) sessionsOf(t entity.Type) []*stepSession {
	all := w.sessions.Load()
	if all == nil {
		return nil
	}
	if ts, ok := (*all)[t]; ok {
		return ts.all
	}
	return nil
}
