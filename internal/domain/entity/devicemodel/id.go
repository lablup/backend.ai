// Package devicemodel holds the kind and the ID type of a device model.
package devicemodel

import "github.com/lablup/backend.ai/internal/domain/entity"

// Kind is the entity kind of a device model.
type Kind struct{}

// Type returns "device_model".
func (Kind) Type() entity.Type { return "device_model" }

// DeviceModelID identifies a device model.
type DeviceModelID = entity.ID[Kind]
