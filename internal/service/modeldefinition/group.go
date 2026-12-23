package modeldefinitionservice

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// GroupStore is what the GroupWriter asks the database. The store of the deployment implements
// it.
type GroupStore interface {
	// DeploymentGroupFileRequests and DeploymentGroupComponentFileRequest decide the
	// permission of the write and return the files it reads.
	DeploymentGroupFileRequests(ctx context.Context, in deployment.CreateDeploymentGroupInput) (map[string]deployment.ModelFileRequest, error)
	DeploymentGroupComponentFileRequest(ctx context.Context, in deployment.AddDeploymentGroupComponentInput) (deployment.ModelFileRequest, error)
	CreateDeploymentGroup(ctx context.Context, in deployment.CreateDeploymentGroupInput, files map[string]deployment.ModelFile) (deployment.DeploymentGroup, error)
	AddDeploymentGroupComponent(ctx context.Context, in deployment.AddDeploymentGroupComponentInput, file deployment.ModelFile) (deployment.DeploymentGroup, error)
}

// GroupWriter writes deployment groups with the model definition files of their model
// deployment components, read with no transaction open. Build it with NewGroupWriter.
type GroupWriter struct {
	store GroupStore
	files *Writer
}

// NewGroupWriter returns the GroupWriter.
func NewGroupWriter(store GroupStore, reader *Reader) (*GroupWriter, error) {
	if store == nil || reader == nil {
		return nil, errors.New("deployment group writer: store and reader are required")
	}
	return &GroupWriter{store: store, files: &Writer{reader: reader}}, nil
}

// CreateDeploymentGroup creates a group with its components.
func (w *GroupWriter) CreateDeploymentGroup(ctx context.Context, in deployment.CreateDeploymentGroupInput) (deployment.DeploymentGroup, error) {
	if err := in.Validate(); err != nil {
		return deployment.DeploymentGroup{}, err
	}
	requests, err := w.store.DeploymentGroupFileRequests(ctx, in)
	files := map[string]deployment.ModelFile{}
	for _, c := range in.Components {
		if c.Kind == deployment.ComponentModelDeployment {
			files[c.Name] = w.files.read(ctx, errcode.Create, requests[c.Name], err)
		}
	}
	return w.store.CreateDeploymentGroup(ctx, in, files)
}

// AddDeploymentGroupComponent adds a component to a group. A deployment component reads no
// file.
func (w *GroupWriter) AddDeploymentGroupComponent(ctx context.Context, in deployment.AddDeploymentGroupComponentInput) (deployment.DeploymentGroup, error) {
	if err := in.Validate(); err != nil {
		return deployment.DeploymentGroup{}, err
	}
	var file deployment.ModelFile
	if in.Component.Kind == deployment.ComponentModelDeployment {
		req, err := w.store.DeploymentGroupComponentFileRequest(ctx, in)
		file = w.files.read(ctx, errcode.Create, req, err)
	}
	return w.store.AddDeploymentGroupComponent(ctx, in, file)
}
