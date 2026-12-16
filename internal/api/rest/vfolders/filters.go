package vfoldersrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/vfolders/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/vfolderapi"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// fields is the part of the admin and the scoped filter that the two share. The generated
// types differ only by the type of the nested lists.
type fields struct {
	autoMounts      *gen.VFolderAutoMountRelationFilter
	cloneable       *bool
	createdAt       *gen.DateTimeFilter
	creatorID       *gen.UUIDFilter
	deletedAt       *gen.DateTimeFilter
	desiredState    *gen.VFolderDesiredStateEnumFilter
	id              *gen.UUIDFilter
	labels          *gen.EntityLabelRelationFilter
	name            *gen.StringFilter
	projectID       *gen.UUIDFilter
	state           *gen.VFolderStateEnumFilter
	storageVolumeID *gen.UUIDFilter
	updatedAt       *gen.DateTimeFilter
	usageMode       *gen.VFolderUsageModeEnumFilter
}

func adminFilter(f gen.AdminVFolderFilter) (vfolder.Filter, error) {
	out, err := baseFilter(fields{
		autoMounts: f.AutoMounts, cloneable: f.Cloneable, createdAt: f.CreatedAt, creatorID: f.CreatorId, deletedAt: f.DeletedAt,
		desiredState: f.DesiredState, id: f.Id, labels: f.Labels, name: f.Name, projectID: f.ProjectId, state: f.State,
		storageVolumeID: f.StorageVolumeId, updatedAt: f.UpdatedAt, usageMode: f.UsageMode,
	})
	if err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND, adminFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, adminFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, adminFilter)
	return out, err
}

func scopedFilter(f gen.ScopedVFolderFilter) (vfolder.Filter, error) {
	out, err := baseFilter(fields{
		autoMounts: f.AutoMounts, cloneable: f.Cloneable, createdAt: f.CreatedAt, creatorID: f.CreatorId, deletedAt: f.DeletedAt,
		desiredState: f.DesiredState, id: f.Id, labels: f.Labels, name: f.Name, projectID: f.ProjectId, state: f.State,
		storageVolumeID: f.StorageVolumeId, updatedAt: f.UpdatedAt, usageMode: f.UsageMode,
	})
	if err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND, scopedFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, scopedFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, scopedFilter)
	return out, err
}

func nested[T any](list *[]T, conv func(T) (vfolder.Filter, error)) ([]vfolder.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]vfolder.Filter, len(*list))
	for i, f := range *list {
		c, err := conv(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f fields) (vfolder.Filter, error) {
	out := vfolder.Filter{Cloneable: f.cloneable}
	var err error
	out.EntityID, out.ProjectID = restfilter.UUID((*restfilter.UUIDInput)(f.id)), restfilter.UUID((*restfilter.UUIDInput)(f.projectID))
	out.CreatorID, out.StorageVolumeID = restfilter.UUID((*restfilter.UUIDInput)(f.creatorID)), restfilter.UUID((*restfilter.UUIDInput)(f.storageVolumeID))
	out.Name = restfilter.String((*restfilter.StringInput)(f.name))
	out.CreatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.createdAt))
	out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.updatedAt))
	out.DeletedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.deletedAt))
	if out.UsageMode, err = restfilter.EnumFilter[gen.VFolderUsageMode, vfolder.UsageMode](vfolderapi.InvalidFilter, (*restfilter.EnumInput[gen.VFolderUsageMode])(f.usageMode)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.VFolderState, lifecycle.State](vfolderapi.InvalidFilter, (*restfilter.EnumInput[gen.VFolderState])(f.state)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.VFolderDesiredState, lifecycle.DesiredState](vfolderapi.InvalidFilter, (*restfilter.EnumInput[gen.VFolderDesiredState])(f.desiredState)); err != nil {
		return out, err
	}
	if f.labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.labels))
	}
	if f.autoMounts != nil {
		if out.AutoMounts, err = autoMountRelation(*f.autoMounts); err != nil {
			return out, err
		}
	}
	return out, nil
}

func autoMountRelation(r gen.VFolderAutoMountRelationFilter) (*vfolder.AutoMountRelationFilter, error) {
	out := &vfolder.AutoMountRelationFilter{Exists: r.Exists}
	var err error
	for _, e := range []struct {
		in  *gen.VFolderAutoMountFilter
		out **vfolder.AutoMountFilter
	}{{r.Some, &out.Some}, {r.Every, &out.Every}, {r.None, &out.None}} {
		if e.in == nil {
			continue
		}
		var f vfolder.AutoMountFilter
		if f, err = autoMountFilter(*e.in); err != nil {
			return nil, err
		}
		*e.out = &f
	}
	return out, nil
}

func autoMountFilter(f gen.VFolderAutoMountFilter) (vfolder.AutoMountFilter, error) {
	var out vfolder.AutoMountFilter
	var err error
	out.EntityID, out.ProjectID = restfilter.UUID((*restfilter.UUIDInput)(f.Id)), restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId))
	out.UserID = restfilter.UUID((*restfilter.UUIDInput)(f.UserId))
	out.VFolderID = restfilter.UUID((*restfilter.UUIDInput)(f.VfolderId))
	out.MountDestination = restfilter.String((*restfilter.StringInput)(f.MountDestination))
	if out.MountPermission, err = restfilter.EnumFilter[gen.VFolderMountPermission, vfolder.MountPermission](vfolderapi.InvalidFilter, (*restfilter.EnumInput[gen.VFolderMountPermission])(f.MountPermission)); err != nil {
		return out, err
	}
	if err := permissionNames(out.MountPermission); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.VFolderAutoMountState, lifecycle.State](vfolderapi.InvalidFilter, (*restfilter.EnumInput[gen.VFolderAutoMountState])(f.State)); err != nil {
		return out, err
	}
	out.CreatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt))
	out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	out.DeletedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.DeletedAt))
	return out, nil
}

// permissionNames changes the read_only and read_write of the enum filter to the ro and rw of
// vfolder.MountPermission. The filter holds the enum names until here.
func permissionNames(f *query.EnumFilter[vfolder.MountPermission]) error {
	if f == nil {
		return nil
	}
	conv := func(p vfolder.MountPermission) (vfolder.MountPermission, error) {
		v, ok := vfolder.MountPermissionOf(string(p))
		if !ok {
			return "", vfolderapi.InvalidFilter("mountPermission is none, read_only or read_write")
		}
		return v, nil
	}
	var err error
	one := func(p **vfolder.MountPermission) {
		if err != nil || *p == nil {
			return
		}
		var v vfolder.MountPermission
		if v, err = conv(**p); err == nil {
			*p = &v
		}
	}
	one(&f.Equals)
	one(&f.NotEquals)
	for _, list := range [][]vfolder.MountPermission{f.In, f.NotIn} {
		for i := range list {
			if err == nil {
				list[i], err = conv(list[i])
			}
		}
	}
	return err
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.VFolderOrderBy) ([]query.Order[vfolder.OrderField], error) {
	out := make([]query.Order[vfolder.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field vfolder.OrderField
			dir   *gen.OrderDirection
		}{
			{vfolder.OrderName, k.Name}, {vfolder.OrderUsageMode, k.UsageMode}, {vfolder.OrderState, k.State},
			{vfolder.OrderCreatedAt, k.CreatedAt}, {vfolder.OrderUpdatedAt, k.UpdatedAt}, {vfolder.OrderDeletedAt, k.DeletedAt},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(vfolderapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[vfolder.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}

// labelInput converts the labels filter of the generated type, which holds pointers of the
// generated filter types, to the input of restfilter.
func labelInput(f *gen.EntityLabelFilter) *restfilter.LabelInput {
	if f == nil {
		return nil
	}
	return &restfilter.LabelInput{
		CreatedAt:  (*restfilter.DateTimeInput)(f.CreatedAt),
		EntityID:   (*restfilter.UUIDInput)(f.EntityId),
		EntityType: (*restfilter.StringInput)(f.EntityType),
		ID:         (*restfilter.UUIDInput)(f.Id),
		Key:        (*restfilter.StringInput)(f.Key),
		UpdatedAt:  (*restfilter.DateTimeInput)(f.UpdatedAt),
		Value:      (*restfilter.StringInput)(f.Value),
	}
}

func labelRelationInput(f gen.EntityLabelRelationFilter) *restfilter.LabelRelationInput {
	return &restfilter.LabelRelationInput{Every: labelInput(f.Every), Exists: f.Exists, None: labelInput(f.None), Some: labelInput(f.Some)}
}
