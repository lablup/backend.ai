package deploymentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// ModelFileRequest returns what the read of the model definition file of CreateModel needs, with
// the gate and the references of CreateModel, so nothing of a folder the acting user cannot use is
// read. It makes no external call and records no audit entry. CreateModel checks everything again.
func (s *Store) ModelFileRequest(ctx context.Context, in deployment.CreateInput) (deployment.ModelFileRequest, error) {
	images, err := s.presetImages(ctx, errcode.Create, in.Revision)
	if err != nil {
		return deployment.ModelFileRequest{}, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, modelFileRead{create: createModelWrite{base: createWrite{s: s, in: in, images: images}}})
}

// modelFileRead is the read of ModelFileRequest.
type modelFileRead struct {
	create createModelWrite
}

func (r modelFileRead) Requirement() rbac.Requirement { return r.create.Requirement() }

func (r modelFileRead) References() []rbac.Requirement { return r.create.References() }

func (modelFileRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r modelFileRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.ModelFileRequest, error) {
	return r.create.base.s.modelFileOf(ctx, tx, errcode.Create, r.create.base.in.Revision)
}

// ModelRevisionFileRequest is ModelFileRequest for AddModelRevision.
func (s *Store) ModelRevisionFileRequest(ctx context.Context, in deployment.AddModelRevisionInput) (deployment.ModelFileRequest, error) {
	images, err := s.presetImages(ctx, errcode.Update, in.Revision)
	if err != nil {
		return deployment.ModelFileRequest{}, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, modelRevisionFileRead{add: addModelRevisionWrite{s: s, in: in, images: images}})
}

// modelRevisionFileRead is the read of ModelRevisionFileRequest.
type modelRevisionFileRead struct {
	add addModelRevisionWrite
}

func (r modelRevisionFileRead) Requirement() rbac.Requirement { return r.add.Requirement() }

func (r modelRevisionFileRead) References() []rbac.Requirement { return r.add.References() }

func (modelRevisionFileRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r modelRevisionFileRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.ModelFileRequest, error) {
	return r.add.s.modelFileOf(ctx, tx, errcode.Update, r.add.in.Revision)
}

// RevisionFileRequest is ModelFileRequest for AddRevision. A revision of a deployment a model
// deployment owns reads a file, and so does one of a model deployment that is not migrated,
// which AddRevision migrates first.
func (s *Store) RevisionFileRequest(ctx context.Context, in deployment.AddRevisionInput) (deployment.ModelFileRequest, error) {
	images, err := s.presetImages(ctx, errcode.Update, in.Revision)
	if err != nil {
		return deployment.ModelFileRequest{}, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, revisionFileRead{add: addRevisionWrite{s: s, in: in, images: images}})
}

// revisionFileRead is the read of RevisionFileRequest.
type revisionFileRead struct {
	add addRevisionWrite
}

func (r revisionFileRead) Requirement() rbac.Requirement { return r.add.Requirement() }

func (r revisionFileRead) References() []rbac.Requirement { return r.add.References() }

func (revisionFileRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r revisionFileRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.ModelFileRequest, error) {
	s, in := r.add.s, r.add.in
	var none deployment.ModelFileRequest
	cur, found, err := db.Optional(s.q.GetDeployment(ctx, tx, in.DeploymentID))
	switch {
	case err != nil:
		return none, db.TranslateError(err, deployment.Type(), errcode.Update)
	case !found || in.Revision.ValidateModelRevision(errcode.Update) != nil:
		return none, nil
	}
	model, err := s.isModel(ctx, tx, in.DeploymentID, cur.ManagedBy.Valid)
	if err != nil || !model {
		return none, err
	}
	return s.modelFileOf(ctx, tx, errcode.Update, in.Revision)
}

// modelFileOf is the model definition file a revision of the request reads, with the operation
// of the request for its errors. A preset, a runtime
// variant or a folder that cannot be used needs no file here: the write refuses the request.
func (s *Store) modelFileOf(ctx context.Context, tx pgx.Tx, op errcode.Operation, in deployment.RevisionInput) (deployment.ModelFileRequest, error) {
	var none deployment.ModelFileRequest
	typ := deployment.Type()
	variantID, mount := in.RuntimeVariantID, in.ModelMount
	if variantID == nil && in.PresetID != nil {
		preset, found, err := db.Optional(s.q.GetRevisionPreset(ctx, tx, *in.PresetID))
		if err != nil {
			return none, db.TranslateError(err, typ, op)
		}
		if found {
			variantID = &preset.RuntimeVariantID
		}
	}
	if variantID == nil || mount == nil {
		return none, nil
	}
	variant, found, err := db.Optional(s.q.GetRuntimeVariantDefinition(ctx, tx, *variantID))
	if err != nil {
		return none, db.TranslateError(err, typ, op)
	}
	if !found || !variant.ReadsVfolderConfigFiles {
		return none, nil
	}
	out := deployment.ModelFileRequest{Needed: true, Folder: deployment.ModelFolder{VFolderID: mount.VFolderID}}
	if mount.DefinitionPath != nil {
		out.Folder.DefinitionPath = *mount.DefinitionPath
	}
	folder, found, err := db.Optional(s.q.GetModelFolder(ctx, tx, mount.VFolderID))
	if err != nil {
		return none, db.TranslateError(err, typ, op)
	}
	switch {
	case !found:
	case folder.Unmanaged:
		out.Folder.Unreadable = "the model folder is unmanaged"
	case !folder.Ready:
		out.Folder.Unreadable = "the model folder is not ready"
	case folder.VolumeName == "":
		out.Folder.Unreadable = "the storage volume of the model folder is deleted"
	default:
		out.Folder.VolumeName, out.Folder.QuotaScopeID, out.Folder.RelativePath = folder.VolumeName, folder.QuotaScopeID, folder.RelativePath
	}
	return out, nil
}
