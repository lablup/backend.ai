package vfolderstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/vfolder/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// The values of projects.type and projects.state the rules read.
const (
	projectTypePersonal   = "personal"
	projectTypeModelStore = "model-store"
	projectStateReady     = "ready"
	volumeStateDeleted    = "deleted"
	permissionCreate      = "create-vfolder"
	limitOverGroup        = "group"
)

// Create makes a vfolder in the state creating, with its permission graph node in the project.
// The gate is the CREATE of the vfolder type in the project, the personal project of the
// acting user when the input names none. The worker makes the folder.
func (s *Store) Create(ctx context.Context, in vfolder.CreateInput) (vfolder.VFolder, error) {
	if err := in.Validate(); err != nil {
		return vfolder.VFolder{}, err
	}
	project, err := s.projectOfCreate(ctx, in.ProjectID)
	if err != nil {
		return vfolder.VFolder{}, err
	}
	p := createParams{
		name: in.Name, project: project, volume: in.StorageVolumeID, usage: in.UsageMode,
		permission: in.DefaultMountPermission, cloneable: in.Cloneable != nil && *in.Cloneable,
	}
	return s.write(ctx, createWrite{s: s, p: p, op: vfolder.CreateOperation()})
}

// write runs w and tells the worker about the new vfolder after the commit.
func (s *Store) write(ctx context.Context, w createWrite) (vfolder.VFolder, error) {
	v, err := pipeline.Write(ctx, s.std.Pipeline, w)
	if err != nil {
		return vfolder.VFolder{}, err
	}
	s.std.Wakeup.Notify(vfolder.Type())
	return v, nil
}

// projectOfCreate returns the project of the input, or the personal project of the acting user.
func (s *Store) projectOfCreate(ctx context.Context, given *entity.ProjectID) (entity.ProjectID, error) {
	if given != nil {
		return *given, nil
	}
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return entity.ProjectID{}, errcode.NewEntity(vfolder.Type(), errcode.Create, errcode.Unauthorized)
	}
	return s.personalProjectOf(ctx, actor.ID, errcode.Create)
}

func (s *Store) personalProjectOf(ctx context.Context, user entity.UserID, op errcode.Operation) (entity.ProjectID, error) {
	got, err := pipeline.ReadPublic(ctx, s.std.Pipeline, personalProjectRead{q: s.q, user: user})
	switch {
	case err != nil:
		return entity.ProjectID{}, db.TranslateError(err, vfolder.Type(), op)
	case !got.found:
		return entity.ProjectID{}, errcode.NewEntity(vfolder.Type(), op, errcode.NotFound).WithMsg("the user has no personal project")
	}
	return got.id, nil
}

// personalProjectRead reads the personal project of a user before the operation, to name the
// scope the gate decides.
type personalProjectRead struct {
	q    *sqlgen.Queries
	user entity.UserID
}

// personalProject is the answer of a personalProjectRead.
type personalProject struct {
	id    entity.ProjectID
	found bool
}

func (personalProjectRead) Operation() rbac.Operation { return vfolder.SearchOperation().Operation }

func (personalProjectRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r personalProjectRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (personalProject, error) {
	id, found, err := db.Optional(r.q.PersonalProjectOfUser(ctx, tx, &r.user))
	return personalProject{id: id, found: found}, err
}

// PartialBulkCreate runs Create for each item, each in its own transaction, so each item is
// gated in its own project. An item that fails is in Failed with its index and does not undo
// the others.
func (s *Store) PartialBulkCreate(ctx context.Context, items []vfolder.CreateInput) (query.Partial[int, vfolder.VFolder], error) {
	if len(items) == 0 || len(items) > vfolder.MaxBulkItems {
		return query.Partial[int, vfolder.VFolder]{}, errcode.NewEntity(vfolder.Type(), errcode.Create, errcode.InvalidInput).
			WithMsg("a bulk create takes from 1 to 100 items")
	}
	var out query.Partial[int, vfolder.VFolder]
	for i, in := range items {
		created, err := s.Create(ctx, in)
		if err != nil {
			out.Failed = append(out.Failed, query.Failure[int]{ID: i, Err: err})
			continue
		}
		out.Successes = append(out.Successes, created)
	}
	return out, nil
}

// Clone makes a personal vfolder of the acting user that the worker fills from the source. The
// gate is the CREATE in the personal project of the user and, as a reference, the READ of the source. The source
// has to be ready, cloneable and on a volume.
func (s *Store) Clone(ctx context.Context, in vfolder.CloneInput) (vfolder.VFolder, error) {
	if err := in.Validate(); err != nil {
		return vfolder.VFolder{}, err
	}
	project, err := s.projectOfCreate(ctx, nil)
	if err != nil {
		return vfolder.VFolder{}, err
	}
	return s.write(ctx, createWrite{s: s, p: createParams{name: in.Name, project: project, source: &in.SourceID}, op: vfolder.CloneOperation()})
}

// createParams are the values of one create: the input of Create, or the values a clone takes
// from its source.
type createParams struct {
	name       string
	project    entity.ProjectID
	volume     *entity.StorageVolumeID
	usage      *vfolder.UsageMode
	permission *vfolder.MountPermission
	cloneable  bool
	source     *entity.VFolderID
}

// createWrite is the write of Create and Clone. The audit entry names the vfolder it made.
type createWrite struct {
	s  *Store
	p  createParams
	op rbac.ScopeOp
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: w.op, Scopes: []entity.RuntimeID{w.p.project.Runtime()}}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (vfolder.VFolder, error) {
	p := w.p
	if p.source != nil {
		src, err := w.s.cloneSource(ctx, tx, *p.source)
		if err != nil {
			return vfolder.VFolder{}, err
		}
		p.volume, p.usage = src.StorageVolumeID, &src.UsageMode
	}
	v, err := row.Create(ctx, w.s.graph, tx, createSpec{s: w.s, p: p})
	if err != nil {
		return vfolder.VFolder{}, err
	}
	items := []vfolder.VFolder{v}
	if err := w.s.fill(ctx, tx, items); err != nil {
		return vfolder.VFolder{}, err
	}
	return items[0], nil
}

// References is the READ of the source of a clone.
func (w createWrite) References() []rbac.Requirement {
	if w.p.source == nil {
		return nil
	}
	return []rbac.Requirement{rbac.SingleRequirement{Op: vfolder.CloneSourceOperation(), ID: w.p.source.Runtime()}}
}

func (createWrite) AuditTargets(v vfolder.VFolder) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// cloneSource locks the source and checks that it can be cloned.
func (s *Store) cloneSource(ctx context.Context, tx pgx.Tx, id entity.VFolderID) (vfolder.VFolder, error) {
	got, found, err := db.Optional(s.q.LockVFolder(ctx, tx, id))
	switch {
	case err != nil:
		return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), errcode.Create)
	case !found:
		return vfolder.VFolder{}, errcode.NewEntity(vfolder.Type(), errcode.Create, errcode.NotFound).WithMsg("the source vfolder does not exist")
	}
	src := toVFolder(sqlgen.GetVFolderRow(got))
	if src.State != lifecycle.StateReady || !src.Cloneable || src.StorageVolumeID == nil {
		return vfolder.VFolder{}, vfolder.ErrCloneSource()
	}
	return src, nil
}

// createSpec is the row.EntityCreator of a vfolder. Record writes the first state with the
// creator as the actor.
type createSpec struct {
	s *Store
	p createParams
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (vfolder.VFolder, error) {
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return vfolder.VFolder{}, errcode.NewEntity(vfolder.Type(), errcode.Create, errcode.Unauthorized)
	}
	where, err := c.s.placement(ctx, tx, c.p, actor)
	if err != nil {
		return vfolder.VFolder{}, err
	}
	if err := c.s.checkVolume(ctx, tx, where, actor); err != nil {
		return vfolder.VFolder{}, err
	}
	if err := c.s.checkLimits(ctx, tx, where); err != nil {
		return vfolder.VFolder{}, err
	}
	perm, err := c.s.defaultPermission(ctx, tx, c.p, where)
	if err != nil {
		return vfolder.VFolder{}, err
	}
	created, err := c.s.q.CreateVFolder(ctx, tx, sqlgen.CreateVFolderParams{
		Name:                   c.p.name,
		ProjectID:              c.p.project,
		StorageVolumeID:        &where.volume,
		QuotaScopeID:           vfolder.QuotaScopeID(where.owner, c.p.project),
		UsageMode:              string(where.usage),
		DefaultMountPermission: string(perm),
		Cloneable:              c.p.cloneable,
		CreatorID:              &actor.ID,
		SourceVfolderID:        c.p.source,
	})
	if err != nil {
		return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), errcode.Create)
	}
	v := toVFolder(sqlgen.GetVFolderRow(created))
	if where.owner == nil {
		err = c.s.q.InsertMountPolicy(ctx, tx, sqlgen.InsertMountPolicyParams{VfolderID: v.ID, UserID: actor.ID, Permission: string(vfolder.MountReadWrite)})
		if err != nil {
			return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), errcode.Create)
		}
	}
	return v, nil
}

func (c createSpec) Record(ctx context.Context, tx pgx.Tx, v vfolder.VFolder) error {
	return c.s.history.RecordState(ctx, tx, history.StateChange{Target: v.ID.Runtime(), To: v.State})
}

func (createSpec) Target(v vfolder.VFolder) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(vfolder.VFolder) []entity.RuntimeID {
	return []entity.RuntimeID{c.p.project.Runtime()}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// placement is where a new vfolder goes, read under the lock of its project and domain.
type placement struct {
	domain  entity.DomainID
	project entity.ProjectID
	// owner is the user of a personal project, nil for another project.
	owner      *entity.UserID
	volume     entity.StorageVolumeID
	group      uuid.NullUUID
	usage      vfolder.UsageMode
	modelStore bool
}

func (w placement) ownerArg() uuid.NullUUID {
	if w.owner == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: w.owner.UUID(), Valid: true}
}

// placement locks the project and its domain, which serializes the creates the limits count,
// and resolves the volume, the usage mode and the owner of the quota scope.
func (s *Store) placement(ctx context.Context, tx pgx.Tx, p createParams, _ requestctx.ActorUser) (placement, error) {
	proj, found, err := db.Optional(s.q.LockProjectForCreate(ctx, tx, p.project))
	switch {
	case err != nil:
		return placement{}, db.TranslateError(err, vfolder.Type(), errcode.Create)
	case !found:
		return placement{}, errcode.NewEntity(vfolder.Type(), errcode.Create, errcode.NotFound).WithMsg("the project does not exist")
	case proj.State != projectStateReady:
		return placement{}, errcode.NewEntity(vfolder.Type(), errcode.Create, errcode.Conflict).WithMsg("the project is not ready")
	}
	if err := s.lockDomainIfLimited(ctx, tx, proj.DomainID); err != nil {
		return placement{}, err
	}
	where := placement{domain: proj.DomainID, project: p.project, usage: vfolder.UsageGeneral, modelStore: proj.Type == projectTypeModelStore}
	if proj.Type == projectTypePersonal {
		where.owner = proj.CreatorID
	}
	if p.usage != nil {
		where.usage = *p.usage
	}
	if where.modelStore {
		if (p.usage != nil && *p.usage != vfolder.UsageModel) || (p.permission != nil && *p.permission != vfolder.MountReadOnly) {
			return placement{}, vfolder.ErrModelStoreUsage(errcode.Create)
		}
		where.usage = vfolder.UsageModel
	}
	return s.placeVolume(ctx, tx, p, where)
}

// lockDomainIfLimited holds the domain row when a storage policy limits the vfolders of the
// domain, so the creates the limit counts run one after the other. A policy that changes
// while a create runs can let the domain pass its limit by the creates of that moment.
func (s *Store) lockDomainIfLimited(ctx context.Context, tx pgx.Tx, domain entity.DomainID) error {
	limited, err := s.q.DomainHasCountLimit(ctx, tx, domain)
	if err != nil {
		return db.TranslateError(err, vfolder.Type(), errcode.Create)
	}
	if !limited {
		return nil
	}
	if _, err := s.q.LockDomainForCreate(ctx, tx, domain); err != nil {
		return db.TranslateError(err, vfolder.Type(), errcode.Create)
	}
	return nil
}

// placeVolume sets the volume and its storage group: the volume of the input, else the default
// volume of the storage profile.
func (s *Store) placeVolume(ctx context.Context, tx pgx.Tx, p createParams, where placement) (placement, error) {
	if p.volume != nil {
		where.volume = *p.volume
	} else {
		id, found, err := db.Optional(s.q.DefaultStorageVolume(ctx, tx, sqlgen.DefaultStorageVolumeParams{
			OwnerUserID: where.ownerArg(), ProjectID: where.project, DomainID: where.domain,
		}))
		switch {
		case err != nil:
			return placement{}, db.TranslateError(err, vfolder.Type(), errcode.Create)
		case !found:
			return placement{}, vfolder.ErrVolumeNotGiven()
		}
		where.volume = entity.NewID[entity.StorageVolumeKind](id)
	}
	vol, found, err := db.Optional(s.q.GetVolumeForCreate(ctx, tx, where.volume))
	switch {
	case err != nil:
		return placement{}, db.TranslateError(err, vfolder.Type(), errcode.Create)
	case !found:
		return placement{}, errcode.NewEntity(vfolder.Type(), errcode.Create, errcode.NotFound).WithMsg("the storage volume does not exist")
	case vol.State == volumeStateDeleted:
		return placement{}, vfolder.ErrVolumeDeleted()
	}
	if vol.StorageGroupID != nil {
		where.group = uuid.NullUUID{UUID: vol.StorageGroupID.UUID(), Valid: true}
	}
	return where, nil
}

// checkVolume refuses an actor no storage policy lets create a vfolder on the volume.
func (s *Store) checkVolume(ctx context.Context, tx pgx.Tx, where placement, actor requestctx.ActorUser) error {
	allowed, err := s.q.VolumeAllows(ctx, tx, sqlgen.VolumeAllowsParams{
		Permission: permissionCreate, OwnerUserID: where.ownerArg(), ActorID: actor.ID,
		ProjectID: where.project, DomainID: where.domain, GroupID: where.group,
	})
	if err != nil {
		return db.TranslateError(err, vfolder.Type(), errcode.Create)
	}
	if !allowed {
		return vfolder.ErrVolumeForbidden()
	}
	return nil
}

// checkLimits rejects a create that reaches the limit of the number of vfolders of the owner
// or the domain, overall or on the storage group of the volume.
func (s *Store) checkLimits(ctx context.Context, tx pgx.Tx, where placement) error {
	hit, found, err := db.Optional(s.q.CountLimitViolation(ctx, tx, sqlgen.CountLimitViolationParams{
		ProjectID: where.project, OwnerUserID: where.ownerArg(), DomainID: where.domain, GroupID: where.group,
	}))
	switch {
	case err != nil:
		return db.TranslateError(err, vfolder.Type(), errcode.Create)
	case !found:
		return nil
	case hit.Over == limitOverGroup:
		return vfolder.ErrCountLimit(fmt.Sprintf("the %s has the most vfolders its storage policy allows on the storage group of the volume", hit.Kind))
	}
	return vfolder.ErrCountLimit(fmt.Sprintf("the %s has the most vfolders its storage policy allows", hit.Kind))
}

// defaultPermission returns the default mount permission of the new vfolder.
func (s *Store) defaultPermission(ctx context.Context, tx pgx.Tx, p createParams, where placement) (vfolder.MountPermission, error) {
	var profile *vfolder.MountPermission
	if p.permission == nil && !where.modelStore {
		got, found, err := db.Optional(s.q.DefaultMountPermissionOfProfile(ctx, tx, sqlgen.DefaultMountPermissionOfProfileParams{
			OwnerUserID: where.ownerArg(), GroupID: where.group, ProjectID: where.project.UUID(), DomainID: where.domain,
		}))
		if err != nil {
			return "", db.TranslateError(err, vfolder.Type(), errcode.Create)
		}
		if found {
			perm := vfolder.MountPermission(got)
			profile = &perm
		}
	}
	return vfolder.DefaultPermission(p.permission, profile, where.owner != nil, where.modelStore), nil
}
