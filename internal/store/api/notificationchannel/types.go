package notificationchannelstore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
)

// Types lists the entity extensions of the channel types. Any authenticated caller reads it; a
// superadmin and a monitor see the disabled ones too.
func (s *Store) Types(ctx context.Context) ([]entityext.Description, error) {
	all, err := s.switcher.ListsAll(ctx)
	if err != nil {
		return nil, err
	}
	return s.registry.List(all), nil
}

// EnableType enables an entity extension and returns its description. It needs a superadmin.
// A name that is not registered is NotFound, and enabling one that is on is not an error.
func (s *Store) EnableType(ctx context.Context, name entityext.Name) (entityext.Description, error) {
	if _, err := s.switcher.Enable(ctx, notificationchannel.Kind, name); err != nil {
		return entityext.Description{}, err
	}
	return s.describe(name)
}

// DisableType disables an entity extension and returns its description. It needs a
// superadmin. A name that is not registered is NotFound, and one that cannot be disabled is
// InvalidInput.
func (s *Store) DisableType(ctx context.Context, name entityext.Name) (entityext.Description, error) {
	if _, err := s.switcher.Disable(ctx, notificationchannel.Kind, name); err != nil {
		return entityext.Description{}, err
	}
	return s.describe(name)
}

// describe returns the description of a registered entity extension, the enabled state as the
// registry holds it.
func (s *Store) describe(name entityext.Name) (entityext.Description, error) {
	for _, d := range s.registry.List(true) {
		if d.Name == name {
			return d, nil
		}
	}
	return entityext.Description{}, notificationchannel.TypeMissing(name)
}
