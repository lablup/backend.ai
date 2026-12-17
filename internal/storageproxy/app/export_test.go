package app

import "github.com/lablup/backend.ai/internal/storageproxy/volume"

// SetBackend makes the worker open the backend of each volume with f.
func (o *WorkerOptions) SetBackend(f func(v VolumeOptions) (volume.Backend, error)) {
	o.backend = func(v VolumeOptions, _ WorkerOptions) (volume.Backend, error) { return f(v) }
}
