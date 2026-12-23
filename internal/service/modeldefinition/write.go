package modeldefinitionservice

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Store is what the Writer asks the database. The store of the deployment implements it.
type Store interface {
	// ModelFileRequest, ModelRevisionFileRequest and RevisionFileRequest decide the permission
	// of the write and return the file it reads.
	ModelFileRequest(ctx context.Context, in deployment.CreateInput) (deployment.ModelFileRequest, error)
	ModelRevisionFileRequest(ctx context.Context, in deployment.AddModelRevisionInput) (deployment.ModelFileRequest, error)
	RevisionFileRequest(ctx context.Context, in deployment.AddRevisionInput) (deployment.ModelFileRequest, error)
	Create(ctx context.Context, in deployment.CreateInput, file deployment.ModelFile) (deployment.Deployment, error)
	CreateModel(ctx context.Context, in deployment.CreateInput, file deployment.ModelFile) (deployment.ModelDeployment, error)
	AddModelRevision(ctx context.Context, in deployment.AddModelRevisionInput, file deployment.ModelFile) (deployment.ModelRevision, error)
	AddRevision(ctx context.Context, in deployment.AddRevisionInput, file deployment.ModelFile) (deployment.Revision, error)
}

// Writer writes the revisions of model deployments with the model definition file of their model
// folder. It reads the file between the read of the request and the write, so no transaction is
// open during the read. Build it with NewWriter.
type Writer struct {
	store  Store
	reader *Reader
}

// NewWriter returns the Writer.
func NewWriter(store Store, reader *Reader) (*Writer, error) {
	if store == nil || reader == nil {
		return nil, errors.New("model deployment writer: store and reader are required")
	}
	return &Writer{store: store, reader: reader}, nil
}

// Create creates a deployment. One with no model reads no file.
func (w *Writer) Create(ctx context.Context, in deployment.CreateInput) (deployment.Deployment, error) {
	if !in.Revision.NamesModel() {
		return w.store.Create(ctx, in, deployment.ModelFile{})
	}
	if err := in.ValidateModel(); err != nil {
		return deployment.Deployment{}, err
	}
	req, err := w.store.ModelFileRequest(ctx, in)
	return w.store.Create(ctx, in, w.read(ctx, errcode.Create, req, err))
}

// CreateModel creates a model deployment with its first model revision.
func (w *Writer) CreateModel(ctx context.Context, in deployment.CreateInput) (deployment.ModelDeployment, error) {
	if err := in.ValidateModel(); err != nil {
		return deployment.ModelDeployment{}, err
	}
	req, err := w.store.ModelFileRequest(ctx, in)
	return w.store.CreateModel(ctx, in, w.read(ctx, errcode.Create, req, err))
}

// AddModelRevision adds a model revision to a model deployment.
func (w *Writer) AddModelRevision(ctx context.Context, in deployment.AddModelRevisionInput) (deployment.ModelRevision, error) {
	if err := in.Validate(); err != nil {
		return deployment.ModelRevision{}, err
	}
	req, err := w.store.ModelRevisionFileRequest(ctx, in)
	return w.store.AddModelRevision(ctx, in, w.read(ctx, errcode.Update, req, err))
}

// AddRevision adds a revision to a deployment. A revision with no model reads no file.
func (w *Writer) AddRevision(ctx context.Context, in deployment.AddRevisionInput) (deployment.Revision, error) {
	if err := in.Revision.Validate(errcode.Update); err != nil {
		return deployment.Revision{}, err
	}
	var file deployment.ModelFile
	if in.Revision.NamesModel() {
		req, err := w.store.RevisionFileRequest(ctx, in)
		file = w.read(ctx, errcode.Update, req, err)
	}
	return w.store.AddRevision(ctx, in, file)
}

// read reads the file of the request. The error of the first read is carried as the one of the
// file: the write decides the permission again and records a refusal, and a write that passes
// answers the error when it needs the file.
func (w *Writer) read(ctx context.Context, op errcode.Operation, req deployment.ModelFileRequest, err error) deployment.ModelFile {
	switch {
	case err != nil:
		return deployment.ModelFile{Asked: true, Err: err}
	case !req.Needed:
		return deployment.ModelFile{}
	}
	return w.reader.Read(ctx, op, req.Folder)
}
