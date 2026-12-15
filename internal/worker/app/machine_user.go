package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workeruser "github.com/lablup/backend.ai/internal/store/worker/user"
	usermachine "github.com/lablup/backend.ai/internal/worker/machines/user"
)

// userSlot is the slot of the Machine of `users`.
type userSlot struct{}

func (userSlot) table() string { return "users" }

func (userSlot) entityType() entity.Type { return entity.UserKind{}.Type() }

func (userSlot) built() bool { return true }

func (userSlot) register(w *reconcile.Worker, d machineDeps) error {
	users, err := workeruser.New(d.pool, d.wake)
	if err != nil {
		return err
	}
	user, err := usermachine.New(users)
	if err != nil {
		return err
	}
	return reconcile.Register(w, user, d.opts)
}
