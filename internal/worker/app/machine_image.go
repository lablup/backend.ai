package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerimage "github.com/lablup/backend.ai/internal/store/worker/image"
	imagemachine "github.com/lablup/backend.ai/internal/worker/machines/image"
)

// imageMachine is the slot of the Machine of `images`.
func imageMachine() machineSlot { return imageMachineSlot{} }

type imageMachineSlot struct{}

func (imageMachineSlot) table() string { return "images" }

func (imageMachineSlot) entityType() entity.Type { return entity.ImageKind{}.Type() }

func (imageMachineSlot) built() bool { return true }

func (imageMachineSlot) register(w *reconcile.Worker, d machineDeps) error {
	images, err := workerimage.New(d.pool)
	if err != nil {
		return err
	}
	img, err := imagemachine.New(images)
	if err != nil {
		return err
	}
	return reconcile.Register(w, img, d.opts)
}
