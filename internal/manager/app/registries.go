package app

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
)

// registries holds the entity extension registry of each entity kind (BEP-1096). An entity
// that adopts entity extensions adds a field with its registry, registers its built-in
// entity extensions in newRegistries and lists the registry in switchables, so the store of
// the enabled states loads and updates it.
type registries struct {
	schedulingProfile   schedulingprofile.Kinds
	idleChecker         *entityext.Registry[idlechecker.Spec]
	artifactRegistry    *artifactregistry.Extensions
	notificationChannel *notificationchannel.Registry
	ingressGateway      *ingressgateway.Registry
	// authProvider holds the kinds of login method, for the instance API and the login. A kind
	// registers itself here when its plugin is built in; the auth slot registers the kind password.
	authProvider *authplugin.Registry
}

// newRegistries builds the registries and registers the built-in entity extensions of each.
func newRegistries() (registries, error) {
	var r registries
	var err error
	if r.schedulingProfile, err = schedulingprofile.NewKinds(); err != nil {
		return r, fmt.Errorf("scheduling profile kinds: %w", err)
	}
	if r.idleChecker, err = idlechecker.NewRegistry(); err != nil {
		return r, fmt.Errorf("idle checker registry: %w", err)
	}
	if r.artifactRegistry, err = artifactregistry.NewExtensions(); err != nil {
		return r, fmt.Errorf("artifact registry extensions: %w", err)
	}
	if r.notificationChannel, err = notificationchannel.NewRegistry(); err != nil {
		return r, fmt.Errorf("notification channel registry: %w", err)
	}
	if r.ingressGateway, err = ingressgateway.NewRegistry(); err != nil {
		return r, fmt.Errorf("ingress gateway registry: %w", err)
	}
	r.authProvider = authplugin.NewRegistry()
	return r, nil
}

// switchables lists the registries the store of the enabled states keeps in step with the
// database.
func (r registries) switchables() []entityext.Switchable {
	out := []entityext.Switchable{}
	out = append(out, r.schedulingProfile.Switchables()...)
	out = append(out, r.idleChecker)
	out = append(out, r.artifactRegistry)
	out = append(out, r.notificationChannel)
	out = append(out, r.ingressGateway)
	out = append(out, r.authProvider)
	return out
}
