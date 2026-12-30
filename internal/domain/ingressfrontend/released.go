package ingressfrontend

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
)

// Released is a releasing ingress frontend whose address is to be closed.
type Released struct {
	Frontend ingressid.FrontendID
	// EnvironmentID is where its routes are, nil for the default one.
	EnvironmentID *entity.ExecutionEnvironmentID
}
