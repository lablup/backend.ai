package logqueryservice

import (
	"sync"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// running counts the queries of each user that run.
type running struct {
	mu     sync.Mutex
	byUser map[entity.UserID]int
	max    int
}

func (r *running) enter(id entity.UserID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byUser[id] >= r.max {
		return false
	}
	r.byUser[id]++
	return true
}

func (r *running) leave(id entity.UserID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byUser[id]--; r.byUser[id] <= 0 {
		delete(r.byUser, id)
	}
}
