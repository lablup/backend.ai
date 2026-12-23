package modeldefinitionservice

import (
	"context"
	"errors"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// DefaultGroupReadTimeout is the time the files of one group request are read in.
const DefaultGroupReadTimeout = 30 * time.Second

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

// GroupOptions tune the GroupWriter. A zero field takes the default.
type GroupOptions struct {
	// ReadTimeout is the time the files of all the components of one request are read in.
	ReadTimeout time.Duration
}

// GroupWriter writes deployment groups with the model definition files of their model
// deployment components, read with no transaction open. Build it with NewGroupWriter.
type GroupWriter struct {
	store  GroupStore
	files  *Writer
	reader *Reader
	opts   GroupOptions
}

// NewGroupWriter returns the GroupWriter.
func NewGroupWriter(store GroupStore, reader *Reader, opts GroupOptions) (*GroupWriter, error) {
	if store == nil || reader == nil {
		return nil, errors.New("deployment group writer: store and reader are required")
	}
	if opts.ReadTimeout == 0 {
		opts.ReadTimeout = DefaultGroupReadTimeout
	}
	return &GroupWriter{store: store, files: &Writer{reader: reader}, reader: reader, opts: opts}, nil
}

// CreateDeploymentGroup creates a group with its components.
func (w *GroupWriter) CreateDeploymentGroup(ctx context.Context, in deployment.CreateDeploymentGroupInput) (deployment.DeploymentGroup, error) {
	if err := in.Validate(); err != nil {
		return deployment.DeploymentGroup{}, err
	}
	requests, err := w.store.DeploymentGroupFileRequests(ctx, in)
	return w.store.CreateDeploymentGroup(ctx, in, w.readAll(ctx, groupRead{components: in.Components, requests: requests, err: err}))
}

// groupRead is the file requests of the components of a group, or the error of their read.
type groupRead struct {
	components []deployment.DeploymentGroupComponentInput
	requests   map[string]deployment.ModelFileRequest
	err        error
}

// readAll reads the file of each model deployment component, one after another and each folder
// and path once, all within ReadTimeout. After a read the Storage Proxy cannot serve, the
// components not read yet carry its error, so the write answers it.
func (w *GroupWriter) readAll(ctx context.Context, in groupRead) map[string]deployment.ModelFile {
	ctx, cancel := context.WithTimeout(ctx, w.opts.ReadTimeout)
	defer cancel()
	files := map[string]deployment.ModelFile{}
	read := map[deployment.ModelFolder]deployment.ModelFile{}
	var down error
	for _, c := range in.components {
		if c.Kind != deployment.ComponentModelDeployment {
			continue
		}
		req := in.requests[c.Name]
		if in.err != nil || !req.Needed {
			files[c.Name] = w.files.read(ctx, errcode.Create, req, in.err)
			continue
		}
		file, ok := read[req.Folder]
		if !ok && down != nil {
			file = deployment.ModelFile{Asked: true, Err: down}
		} else if !ok {
			var unavailable bool
			file, unavailable = w.reader.read(ctx, errcode.Create, req.Folder)
			if unavailable {
				down = file.Err
			}
			read[req.Folder] = file
		}
		files[c.Name] = file
	}
	return files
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
		one := groupRead{components: []deployment.DeploymentGroupComponentInput{in.Component}, requests: map[string]deployment.ModelFileRequest{in.Component.Name: req}, err: err}
		file = w.readAll(ctx, one)[in.Component.Name]
	}
	return w.store.AddDeploymentGroupComponent(ctx, in, file)
}
