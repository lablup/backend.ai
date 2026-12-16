package sessionprofilesrest

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/sessionprofiles/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/sessionprofileapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops sessionprofileapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, stores sessionprofileapi.Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.SessionProfiles}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminCreateSessionProfile creates a session profile.
func (h *Handler) AdminCreateSessionProfile(ctx context.Context, req gen.AdminCreateSessionProfileRequestObject) (gen.AdminCreateSessionProfileResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	p, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateSessionProfile201JSONResponse(response(p)), nil
}

// GetSessionProfile reads one session profile.
func (h *Handler) GetSessionProfile(ctx context.Context, req gen.GetSessionProfileRequestObject) (gen.GetSessionProfileResponseObject, error) {
	p, err := h.ops.Get(ctx, profileID(req.SessionProfileId))
	if err != nil {
		return nil, err
	}
	return gen.GetSessionProfile200JSONResponse(response(p)), nil
}

// UpdateSessionProfile changes the fields sent.
func (h *Handler) UpdateSessionProfile(ctx context.Context, req gen.UpdateSessionProfileRequestObject) (gen.UpdateSessionProfileResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	p, err := h.ops.Update(ctx, profileID(req.SessionProfileId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateSessionProfile200JSONResponse(response(p)), nil
}

// PurgeSessionProfile deletes a session profile.
func (h *Handler) PurgeSessionProfile(ctx context.Context, req gen.PurgeSessionProfileRequestObject) (gen.PurgeSessionProfileResponseObject, error) {
	p, err := h.ops.Purge(ctx, profileID(req.SessionProfileId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeSessionProfile200JSONResponse(response(p)), nil
}

// PartialBulkUpdateSessionProfile updates each profile of the items.
func (h *Handler) PartialBulkUpdateSessionProfile(ctx context.Context, req gen.PartialBulkUpdateSessionProfileRequestObject) (gen.PartialBulkUpdateSessionProfileResponseObject, error) {
	items := make([]sessionprofile.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = sessionprofile.UpdateItem{ID: profileID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateSessionProfile200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeSessionProfile deletes each profile of the ids.
func (h *Handler) PartialBulkPurgeSessionProfile(ctx context.Context, req gen.PartialBulkPurgeSessionProfileRequestObject) (gen.PartialBulkPurgeSessionProfileResponseObject, error) {
	ids := make([]entity.SessionProfileID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = profileID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeSessionProfile200JSONResponse(payload(res)), nil
}

func payload(res query.Partial[entity.SessionProfileID, sessionprofile.Profile]) gen.PartialBulkSessionProfilePayload {
	out := gen.PartialBulkSessionProfilePayload{
		Successes: make([]gen.SessionProfile, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: sessionprofileapi.FailureMessage(f.Err)})
	}
	return out
}

// AdminSearchSessionProfiles reads one page of session profiles.
func (h *Handler) AdminSearchSessionProfiles(ctx context.Context, req gen.AdminSearchSessionProfilesRequestObject) (gen.AdminSearchSessionProfilesResponseObject, error) {
	var in sessionprofile.SearchInput
	if b := req.Body; b != nil {
		var err error
		var f *gen.AdminSessionProfileFilter
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if f = b.Filter; f != nil {
			if in.Filter, err = adminFilter(*f); err != nil {
				return nil, err
			}
		}
	}
	found, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchSessionProfiles200JSONResponse(page(found)), nil
}

// ScopedSearchSessionProfiles reads one page of the session profiles of the users, projects
// and domains of the scope.
func (h *Handler) ScopedSearchSessionProfiles(ctx context.Context, req gen.ScopedSearchSessionProfilesRequestObject) (gen.ScopedSearchSessionProfilesResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	found, err := h.ops.ScopedSearch(ctx, sessionprofile.ScopedSearchInput{Scope: scopeOf(b.Scope), SearchInput: in})
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchSessionProfiles200JSONResponse(page(found)), nil
}

// AdminAggregateSessionProfiles counts the session profiles.
func (h *Handler) AdminAggregateSessionProfiles(ctx context.Context, req gen.AdminAggregateSessionProfilesRequestObject) (gen.AdminAggregateSessionProfilesResponseObject, error) {
	var in sessionprofile.AggregateInput
	if b := req.Body; b != nil && b.Filter != nil {
		var err error
		if in.Filter, err = adminFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateSessionProfiles200JSONResponse(gen.SessionProfileAggregate{
		Total: gen.SessionProfileAggregateValues{Count: res.Total.Count},
	}), nil
}

func profileID(id openapi_types.UUID) entity.SessionProfileID {
	return entity.NewID[entity.SessionProfileKind](id)
}

func scopeOf(s gen.SessionProfileScope) sessionprofile.Scope {
	var out sessionprofile.Scope
	if s.UserIds != nil {
		out.UserIDs = *s.UserIds
	}
	if s.ProjectIds != nil {
		out.ProjectIDs = *s.ProjectIds
	}
	if s.DomainIds != nil {
		out.DomainIDs = *s.DomainIds
	}
	return out
}

func searchInput(limit, offset *int, orderBy *[]gen.SessionProfileOrderBy) (sessionprofile.SearchInput, error) {
	var in sessionprofile.SearchInput
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page = page
	if orderBy != nil {
		in.Order, err = orders(*orderBy)
	}
	return in, err
}

func page(found query.Result[sessionprofile.Profile]) gen.SessionProfilePage {
	out := gen.SessionProfilePage{Items: make([]gen.SessionProfile, 0, len(found.Items)), TotalCount: found.Total}
	for _, p := range found.Items {
		out.Items = append(out.Items, response(p))
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.SessionProfileOrderBy) ([]query.Order[sessionprofile.OrderField], error) {
	out := make([]query.Order[sessionprofile.OrderField], 0, len(keys))
	for _, k := range keys {
		var field sessionprofile.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = sessionprofile.OrderCreatedAt, *k.CreatedAt
		case k.Name != nil:
			field, dir = sessionprofile.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(sessionprofileapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[sessionprofile.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func createInput(b gen.CreateSessionProfileInput) (sessionprofile.CreateInput, error) {
	in := sessionprofile.CreateInput{
		Name: b.Name, ContainerUID: b.ContainerUid, ContainerMainGID: b.ContainerMainGid, UseSudo: b.UseSudo,
	}
	if b.SupplementaryGids != nil {
		in.SupplementaryGIDs = *b.SupplementaryGids
	}
	if b.ClusterMode != nil {
		m := clusterModeOf(*b.ClusterMode)
		in.ClusterMode = &m
	}
	if b.InterpolationDelimiters != nil {
		in.InterpolationDelimiters = delimitersOf(*b.InterpolationDelimiters)
	}
	if k := b.Kernel; k != nil {
		var err error
		if in.Kernel, err = kernelInput(*k); err != nil {
			return in, err
		}
	}
	return in, nil
}

func kernelInput(k gen.SessionProfileKernelInput) (sessionprofile.KernelInput, error) {
	out := sessionprofile.KernelInput{
		ImageID: k.ImageId, SharedMemory: k.SharedMemory, StartupCommand: k.StartupCommand,
		BootstrapScript: k.BootstrapScript, BatchTimeoutSeconds: k.BatchTimeoutSeconds,
	}
	if k.Resources != nil {
		out.Resources = slotsOf(*k.Resources)
	}
	if k.Mounts != nil {
		out.Mounts = mountsOf(*k.Mounts)
	}
	if k.Environ != nil {
		raw, err := environOf(errcode.Create, *k.Environ)
		if err != nil {
			return out, err
		}
		out.Environ = raw
	}
	return out, nil
}

// updateInput converts an update body: a field left out is omitted, and a null clears.
func updateInput(b gen.UpdateSessionProfileInput) (sessionprofile.UpdateInput, error) {
	in := sessionprofile.UpdateInput{
		Name: b.Name, SupplementaryGIDs: b.SupplementaryGids,
		ContainerUID: b.ContainerUid, ContainerMainGID: b.ContainerMainGid, UseSudo: b.UseSudo,
	}
	switch {
	case b.ClusterMode.IsNull():
		in.ClusterMode = patch.Null[sessionprofile.ClusterMode]()
	case b.ClusterMode.IsSet():
		s, _ := b.ClusterMode.Get()
		in.ClusterMode = patch.Set(clusterModeOf(gen.ClusterMode(s)))
	}
	switch {
	case b.InterpolationDelimiters.IsNull():
		in.InterpolationDelimiters = patch.Null[[]sessionprofile.Delimiter]()
	case b.InterpolationDelimiters.IsSet():
		d, _ := b.InterpolationDelimiters.Get()
		in.InterpolationDelimiters = patch.Set(delimitersOf(d))
	}
	if k := b.Kernel; k != nil {
		var err error
		if in.Kernel, err = kernelUpdate(*k); err != nil {
			return in, err
		}
	}
	return in, nil
}

func kernelUpdate(k gen.UpdateSessionProfileKernelInput) (*sessionprofile.KernelUpdate, error) {
	out := &sessionprofile.KernelUpdate{
		SharedMemory: k.SharedMemory, StartupCommand: k.StartupCommand,
		BootstrapScript: k.BootstrapScript, BatchTimeoutSeconds: k.BatchTimeoutSeconds,
	}
	switch {
	case k.ImageId.IsNull():
		out.ImageID = patch.Null[uuid.UUID]()
	case k.ImageId.IsSet():
		s, _ := k.ImageId.Get()
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, sessionprofileapi.InvalidInput(errcode.Update, "image_id is not a UUID")
		}
		out.ImageID = patch.Set(id)
	}
	if k.Resources != nil {
		s := slotsOf(*k.Resources)
		out.Resources = &s
	}
	if k.Mounts != nil {
		m := mountsOf(*k.Mounts)
		out.Mounts = &m
	}
	if k.Environ != nil {
		raw, err := environOf(errcode.Update, *k.Environ)
		if err != nil {
			return nil, err
		}
		out.Environ = &raw
	}
	return out, nil
}

func environOf(op errcode.Operation, v gen.JSON) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, sessionprofileapi.InvalidInput(op, "environ is not valid JSON")
	}
	return raw, nil
}

func slotsOf(in []gen.ResourceSlotQuantityInput) []sessionprofile.Slot {
	out := make([]sessionprofile.Slot, len(in))
	for i, s := range in {
		out[i] = sessionprofile.Slot{SlotName: s.SlotName, Quantity: s.Quantity}
	}
	return out
}

func mountsOf(in []gen.SessionProfileMountInput) []sessionprofile.Mount {
	out := make([]sessionprofile.Mount, len(in))
	for i, m := range in {
		out[i] = sessionprofile.Mount{VFolderID: m.VfolderId, MountDestination: m.MountDestination, Subpath: m.Subpath}
		if m.MountPermission != nil {
			p := mountPermissionOf(*m.MountPermission)
			out[i].MountPermission = &p
		}
	}
	return out
}

func delimitersOf(in []gen.ServiceArgumentInterpolationDelimiterInput) []sessionprofile.Delimiter {
	out := make([]sessionprofile.Delimiter, len(in))
	for i, d := range in {
		out[i] = sessionprofile.Delimiter{Start: d.Start, End: d.End}
	}
	return out
}

// The database writes the cluster mode with a hyphen and the mount permission as ro and rw.
func clusterModeOf(m gen.ClusterMode) sessionprofile.ClusterMode {
	switch m {
	case gen.MultiNode:
		return sessionprofile.MultiNode
	case gen.SingleNode:
		return sessionprofile.SingleNode
	}
	return sessionprofile.ClusterMode(m)
}

func clusterModeResponse(m sessionprofile.ClusterMode) gen.ClusterMode {
	switch m {
	case sessionprofile.MultiNode:
		return gen.MultiNode
	case sessionprofile.SingleNode:
		return gen.SingleNode
	}
	return gen.ClusterMode(m)
}

func mountPermissionOf(p gen.VFolderMountPermission) sessionprofile.MountPermission {
	switch p {
	case gen.ReadOnly:
		return sessionprofile.MountReadOnly
	case gen.ReadWrite:
		return sessionprofile.MountReadWrite
	case gen.None:
		return sessionprofile.MountNone
	}
	return sessionprofile.MountPermission(p)
}

func mountPermissionResponse(p sessionprofile.MountPermission) gen.VFolderMountPermission {
	switch p {
	case sessionprofile.MountReadOnly:
		return gen.ReadOnly
	case sessionprofile.MountReadWrite:
		return gen.ReadWrite
	case sessionprofile.MountNone:
		return gen.None
	}
	return gen.VFolderMountPermission(p)
}

func response(p sessionprofile.Profile) gen.SessionProfile {
	k := p.Kernel
	kernel := gen.SessionProfileKernel{
		BatchTimeoutSeconds: k.BatchTimeoutSeconds, BootstrapScript: k.BootstrapScript, StartupCommand: k.StartupCommand,
		SharedMemory: k.SharedMemory, Environ: json.RawMessage(k.Environ),
		Resources: make([]gen.ResourceSlotQuantity, len(k.Resources)),
		Mounts:    make([]gen.SessionProfileMount, len(k.Mounts)),
	}
	if k.ImageID != nil {
		id := openapi_types.UUID(*k.ImageID)
		kernel.ImageId = &id
	}
	for i, s := range k.Resources {
		kernel.Resources[i] = gen.ResourceSlotQuantity{SlotName: s.SlotName, Quantity: s.Quantity}
	}
	for i, m := range k.Mounts {
		kernel.Mounts[i] = gen.SessionProfileMount{VfolderId: m.VFolderID, MountDestination: m.MountDestination, Subpath: m.Subpath}
		if m.MountPermission != nil {
			v := mountPermissionResponse(*m.MountPermission)
			kernel.Mounts[i].MountPermission = &v
		}
	}
	out := gen.SessionProfile{
		Id: p.ID.UUID(), Name: p.Name, ContainerUid: p.ContainerUID, ContainerMainGid: p.ContainerMainGID,
		SupplementaryGids: p.SupplementaryGIDs, UseSudo: p.UseSudo, Kernel: kernel,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	if out.SupplementaryGids == nil {
		out.SupplementaryGids = []int{}
	}
	if p.ClusterMode != nil {
		m := clusterModeResponse(*p.ClusterMode)
		out.ClusterMode = &m
	}
	if p.InterpolationDelimiters != nil {
		d := make([]gen.ServiceArgumentInterpolationDelimiter, len(p.InterpolationDelimiters))
		for i, v := range p.InterpolationDelimiters {
			d[i] = gen.ServiceArgumentInterpolationDelimiter{Start: v.Start, End: v.End}
		}
		out.InterpolationDelimiters = &d
	}
	return out
}
