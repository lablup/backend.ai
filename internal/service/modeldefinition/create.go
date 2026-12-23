package modeldefinitionservice

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Store is what the Creator asks the database. The store of the deployment implements it.
type Store interface {
	// ModelFileRequest decides the permission of the creation and returns the file it reads.
	ModelFileRequest(ctx context.Context, in deployment.CreateInput) (deployment.ModelFileRequest, error)
	CreateModel(ctx context.Context, in deployment.CreateInput, file deployment.ModelFile) (deployment.ModelDeployment, error)
}

// Creator creates a model deployment with the model definition file of its model folder. Build it
// with NewCreator.
type Creator struct {
	store  Store
	reader *Reader
}

// NewCreator returns the Creator.
func NewCreator(store Store, reader *Reader) (*Creator, error) {
	if store == nil || reader == nil {
		return nil, errors.New("model deployment creator: store and reader are required")
	}
	return &Creator{store: store, reader: reader}, nil
}

// CreateModel reads the model definition file between the read of the request and the write, so no
// transaction is open during the read.
func (c *Creator) CreateModel(ctx context.Context, in deployment.CreateInput) (deployment.ModelDeployment, error) {
	if err := in.ValidateModel(); err != nil {
		return deployment.ModelDeployment{}, err
	}
	var file deployment.ModelFile
	// A request that cannot be read asks for no file: the write decides again, answers why and
	// records it.
	if req, err := c.store.ModelFileRequest(ctx, in); err == nil && req.Needed {
		file = c.reader.Read(ctx, errcode.Create, req.Folder)
	}
	return c.store.CreateModel(ctx, in, file)
}
