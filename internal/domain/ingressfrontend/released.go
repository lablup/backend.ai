package ingressfrontend

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
)

// Released is a releasing ingress frontend whose address is to be closed.
type Released struct {
	Frontend ingressid.FrontendID
	// EnvironmentID is where its routes are, nil for the default one.
	EnvironmentID *entity.ExecutionEnvironmentID
}

// EndedGroup is a replica group whose app Service is to be deleted.
type EndedGroup struct {
	ID uuid.UUID
	// EnvironmentID is where its Service is, nil for the default one.
	EnvironmentID *entity.ExecutionEnvironmentID
}

// EndedSession is a finished session whose app Service is to be deleted.
type EndedSession struct {
	ID entity.SessionID
	// EnvironmentID is where its Service is, nil for the default one.
	EnvironmentID *entity.ExecutionEnvironmentID
}
