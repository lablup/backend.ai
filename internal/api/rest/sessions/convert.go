package sessionsrest

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func failureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= 500 || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}

// Responses converts sessions as the handlers of the tag do: the details, the sessions they
// depend on and the agents they are designated to are named by id. Another tag that
// lists sessions uses it.
func Responses(ctx context.Context, st Stores, ss []session.Session) ([]gen.Session, error) {
	if len(ss) == 0 {
		return []gen.Session{}, nil
	}
	return (&Handler{recipes: st.Recipes, ops: st.Sessions, checks: st.IdleCheckers}).responses(ctx, ss)
}

// response converts one session.
func (h *Handler) response(ctx context.Context, s session.Session) (gen.Session, error) {
	out, err := h.responses(ctx, []session.Session{s})
	if err != nil {
		return gen.Session{}, err
	}
	return out[0], nil
}

// responses converts sessions with one read of their details.
func (h *Handler) responses(ctx context.Context, ss []session.Session) ([]gen.Session, error) {
	ids := make([]entity.SessionID, len(ss))
	for i, s := range ss {
		ids[i] = s.ID
	}
	details, err := sessionapi.DetailsOf(ctx, h.ops, ids)
	if err != nil {
		return nil, err
	}
	sources := make([]recipeentity.Source, len(ss))
	for i, s := range ss {
		sources[i] = details[s.ID].Recipe
	}
	refs, err := recipeapi.ReadRefs(ctx, h.recipes, sources)
	if err != nil {
		return nil, err
	}
	out := make([]gen.Session, len(ss))
	for i, s := range ss {
		d := details[s.ID]
		out[i] = sessionResponse(s, d)
		ref := refs.Of(d.Recipe)
		out[i].RecipeId, out[i].RecipeRevisionId, out[i].RecipeConfigurationId = ref.RecipeID, ref.RevisionID, ref.ConfigurationID
	}
	return out, nil
}

func waitReasonResponse(w *session.WaitReason) *gen.SessionWaitReason {
	if w == nil {
		return nil
	}
	return &gen.SessionWaitReason{Kind: gen.SessionWaitKind(w.Kind), Message: w.Message}
}

// idleCheckResponse converts an idle check result of a session.
func idleCheckResponse(c idlechecker.SessionCheck) gen.SessionIdleCheck {
	out := gen.SessionIdleCheck{
		IdleCheckerId: c.IdleCheckerID.UUID(), LastStatus: gen.IdleCheckPhase(c.LastStatus), LastMessage: c.LastMessage,
		ExpireAt: c.ExpireAt, IsManual: c.IsManual, UpdatedAt: c.UpdatedAt,
	}
	if c.ManuallyTriggeredBy != nil {
		id := c.ManuallyTriggeredBy.UUID()
		out.ManuallyTriggeredBy = &id
	}
	return out
}

func sessionResponse(s session.Session, d session.Detail) gen.Session {
	out := gen.Session{
		Id: s.ID.UUID(), Name: s.Name, SessionType: gen.SessionType(s.Kind), Tier: int(s.Tier), Priority: int(s.Priority),
		IsPreemptible: s.IsPreemptible, ClusterMode: clusterMode(s.ClusterMode), ClusterSize: int(s.ClusterSize),
		Tag: s.Tag, CallbackUrl: s.CallbackURL, UseSudo: s.UseSudo,
		AgentSelectionPolicy: gen.AgentSelectionPolicy(s.AgentSelectionPolicy),
		DesiredState:         gen.SessionDesiredState(s.DesiredState), State: gen.SessionState(s.State), Result: gen.SessionResult(s.Result),
		StartedAt: s.StartedAt, TerminatedAt: s.TerminatedAt, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
		DomainId: d.DomainID.UUID(), MainKernelGroupId: d.MainKernelGroupID.UUID(), ProjectId: s.ProjectID.UUID(),
		ResourceGroupId:     s.ResourceGroupID.UUID(),
		DependencyIds:       idsOf(d.Dependencies),
		DesignatedAgentIds:  idsOf(d.DesignatedAgents),
		ResourceAllocation:  allocationResponse(d.Allocation),
		RecipeChangedFields: recipeapi.ChangedFields(d.Recipe),
		Apps:                appResponses(d.Apps),
		WaitReason:          waitReasonResponse(d.WaitReason),
	}
	if s.UserID != nil {
		id := s.UserID.UUID()
		out.UserId = &id
	}
	if s.NetworkID != nil {
		id := s.NetworkID.UUID()
		out.NetworkId = &id
	}
	if s.NetworkType != nil {
		t := gen.SessionNetworkType(*s.NetworkType)
		out.NetworkType = &t
	}
	if s.SessionGroupID != nil {
		id := s.SessionGroupID.UUID()
		out.SessionGroupId = &id
	}
	if s.ReplicaID != nil {
		out.ReplicaId = s.ReplicaID
	}
	if s.Interpolation != nil {
		in := &gen.ServiceArgumentInterpolation{Delimiters: make([]gen.ServiceArgumentInterpolationDelimiter, len(s.Interpolation.Delimiters))}
		for i, d := range s.Interpolation.Delimiters {
			in.Delimiters[i] = gen.ServiceArgumentInterpolationDelimiter{Start: d.Start, End: d.End}
		}
		out.Interpolation = in
	}
	if s.Batch != nil {
		b := &gen.SessionBatch{RequestedStartsAt: s.Batch.RequestedStartsAt}
		if s.Batch.TimeoutSec != nil {
			t := int(*s.Batch.TimeoutSec)
			b.BatchTimeoutSec = &t
		}
		out.Batch = b
	}
	return out
}

func startAppInput(in gen.StartSessionAppInput) session.StartAppInput {
	out := session.StartAppInput{Name: in.Name}
	if in.Arguments != nil {
		for _, a := range *in.Arguments {
			argument := session.AppArgument{Name: a.Name}
			if a.Values != nil {
				argument.Values = *a.Values
			}
			out.Arguments = append(out.Arguments, argument)
		}
	}
	if in.Environ != nil {
		for _, e := range *in.Environ {
			out.Environ = append(out.Environ, session.EnvironInput{Key: e.Key, Value: e.Value})
		}
	}
	return out
}

// appRequestResponse converts a request without the values of its arguments and environment
// variables.
func appRequestResponse(v session.AppRequest) gen.SessionAppRequest {
	return gen.SessionAppRequest{
		Id:            v.ID.UUID(),
		SessionId:     v.SessionID.UUID(),
		KernelId:      v.KernelID.UUID(),
		AppName:       v.AppName,
		Operation:     gen.SessionAppOperation(v.Operation),
		Status:        gen.SessionAppRequestStatus(v.Status),
		ArgumentNames: v.ArgumentNames(),
		EnvironNames:  v.EnvironNames(),
		ErrorMessage:  v.ErrorMessage,
		CreatedAt:     v.CreatedAt,
		UpdatedAt:     v.UpdatedAt,
	}
}

func appResponses(apps []session.App) []gen.SessionApp {
	out := make([]gen.SessionApp, len(apps))
	for i, a := range apps {
		out[i] = gen.SessionApp{Name: a.Name, Protocol: gen.SessionAppProtocol(a.Protocol), Port: int(a.Port)}
		if a.GroupID != nil {
			out[i].IngressGatewayGroupId = new(a.GroupID.UUID())
		}
	}
	return out
}

func clusterMode(m session.ClusterMode) gen.ClusterMode {
	if m == session.MultiNode {
		return gen.MultiNode
	}
	return gen.SingleNode
}

func allocationResponse(totals []session.SlotTotal) gen.SessionResourceAllocation {
	out := gen.SessionResourceAllocation{Requested: []gen.ResourceSlotQuantity{}, Used: []gen.ResourceSlotQuantity{}}
	for _, t := range totals {
		out.Requested = append(out.Requested, gen.ResourceSlotQuantity{SlotName: t.SlotName, Quantity: t.Requested})
		if t.Used != "" {
			out.Used = append(out.Used, gen.ResourceSlotQuantity{SlotName: t.SlotName, Quantity: t.Used})
		}
	}
	return out
}

func kernelGroupResponse(g session.KernelGroup) gen.KernelGroup {
	out := gen.KernelGroup{
		Id: g.ID.UUID(), SessionId: g.SessionID.UUID(), Role: g.Role, ReplicaCount: int(g.ReplicaCount),
		ImageName: g.ImageName, Architecture: g.Architecture, StartupCommand: g.StartupCommand, RunsImageCommand: g.RunsImageCommand,
		BootstrapScript: g.BootstrapScript, PreopenPorts: make([]int, len(g.PreopenPorts)), CudaDevices: int(g.CudaDevices), CreatedAt: g.CreatedAt,
	}
	for i, p := range g.PreopenPorts {
		out.PreopenPorts[i] = int(p)
	}
	if g.DeviceModelID != nil {
		id := g.DeviceModelID.UUID()
		out.DeviceModelId = &id
	}
	if g.ImageID != nil {
		id := g.ImageID.UUID()
		out.ImageId = &id
	}
	if g.Shmem != nil {
		out.Shmem = &gen.BinarySizeInfo{Expr: session.SizeBytes(*g.Shmem), Display: session.FormatSize(*g.Shmem)}
	}
	return out
}

func kernelResponse(k session.Kernel) gen.Kernel {
	out := gen.Kernel{
		Id: k.ID.UUID(), SessionId: k.SessionID.UUID(), KernelGroupId: k.KernelGroupID.UUID(), ClusterRole: k.ClusterRole,
		ClusterIdx: int(k.ClusterIdx), LocalRank: int(k.LocalRank), ClusterHostname: k.ClusterHostname,
		State: gen.KernelState(k.State), StateChangedAt: k.StateChangedAt, Result: gen.SessionResult(k.Result),
		StartedAt: k.StartedAt, TerminatedAt: k.TerminatedAt, CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
	}
	if k.AgentID != nil {
		id := k.AgentID.UUID()
		out.AgentId = &id
	}
	if k.ExitCode != nil {
		c := int(*k.ExitCode)
		out.ExitCode = &c
	}
	return out
}

func updateInput(b gen.UpdateSessionInput) session.UpdateInput {
	out := session.UpdateInput{Name: b.Name, Tag: b.Tag}
	if b.Tier != nil {
		t := int32(*b.Tier)
		out.Tier = &t
	}
	return out
}

func int32Ptr(v *int) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

func uuids[K entity.Kind](ids *[]openapi_types.UUID) []entity.ID[K] {
	if ids == nil {
		return nil
	}
	out := make([]entity.ID[K], len(*ids))
	for i, id := range *ids {
		out[i] = entity.NewID[K](id)
	}
	return out
}

func idPtr[K entity.Kind](id *openapi_types.UUID) *entity.ID[K] {
	if id == nil {
		return nil
	}
	v := entity.NewID[K](*id)
	return &v
}

// frontendInputs converts the ingress frontends of a create. The list is not nil, apart from one
// left out.
func frontendInputs(in []gen.SessionIngressFrontendInput) ([]session.AppFrontendInput, error) {
	out := make([]session.AppFrontendInput, len(in))
	for i, f := range in {
		out[i] = session.AppFrontendInput{
			AppName: f.AppName, GroupID: entity.NewID[ingressgatewaygroupentity.Kind](f.IngressGatewayGroupId),
			Subdomain: f.Subdomain, Port: f.Port,
		}
		if f.PortEnforcement != nil {
			if !f.PortEnforcement.Valid() {
				return nil, notAnEnumValue("port enforcement", string(*f.PortEnforcement))
			}
			out[i].Enforcement = session.PortEnforcement(*f.PortEnforcement)
		}
	}
	return out, nil
}

// createInput converts the body of a create.
func createInput(b gen.CreateSessionInput) (session.CreateInput, error) {
	out := session.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](b.ProjectId), UserID: idPtr[entity.UserKind](b.UserId), Name: b.Name, Tag: b.Tag,
		CallbackURL: b.CallbackUrl, IsPreemptible: b.IsPreemptible, SessionTemplateID: b.SessionTemplateId,
		RunsImageCommand: b.RunsImageCommand,
		ClusterSize:      int32Ptr(b.ClusterSize), Tier: int32Ptr(b.Tier), Priority: int32Ptr(b.Priority),
		ResourceGroupID: idPtr[entity.ResourceGroupKind](b.ResourceGroupId), NetworkID: idPtr[entity.NetworkKind](b.NetworkId),
		SessionGroupID: idPtr[entity.SessionGroupKind](b.SessionGroupId),
		AgentIDs:       uuids[entity.AgentKind](b.AgentIds), Dependencies: uuids[entity.SessionKind](b.Dependencies),
	}
	if b.SessionType != nil {
		k, err := sessionKind(*b.SessionType)
		if err != nil {
			return out, err
		}
		out.Kind = &k
	}
	if b.ClusterMode != nil {
		m, err := createClusterMode(*b.ClusterMode)
		if err != nil {
			return out, err
		}
		out.ClusterMode = &m
	}
	if b.AgentSelectionPolicy != nil {
		p, err := agentSelectionPolicy(*b.AgentSelectionPolicy)
		if err != nil {
			return out, err
		}
		out.AgentSelectionPolicy = &p
	}
	if b.Interpolation != nil {
		out.Interpolation = &session.Interpolation{}
		for _, d := range b.Interpolation.Delimiters {
			out.Interpolation.Delimiters = append(out.Interpolation.Delimiters, session.Delimiter{Start: d.Start, End: d.End})
		}
	}
	if x := b.Batch; x != nil {
		out.Batch = &session.BatchInput{StartupCommand: x.StartupCommand, StartsAt: x.StartsAt, TimeoutSec: int32Ptr(x.TimeoutSec)}
	}
	var err error
	if b.IngressFrontends != nil {
		if out.IngressFrontends, err = frontendInputs(*b.IngressFrontends); err != nil {
			return out, err
		}
	}
	if b.Recipe != nil {
		if out.Recipe, err = recipeRequest(*b.Recipe); err != nil {
			return out, err
		}
		out.RecipeDeviceModelID = idPtr[devicemodelentity.Kind](b.Recipe.DeviceModelId)
	}
	out.KernelGroup, err = kernelGroupInput(kernelGroupFields{
		image: b.ImageId, resources: b.Resources, shmem: b.Shmem, environ: b.Environ, mounts: b.Mounts,
		ports: b.PreopenPorts, bootstrap: b.BootstrapScript, deviceModel: b.DeviceModelId,
	})
	if err != nil {
		return out, err
	}
	if b.KernelGroups != nil {
		for _, g := range *b.KernelGroups {
			kg, err := kernelGroupInput(kernelGroupFields{
				role: g.Role, replicas: g.ReplicaCount, image: g.ImageId, resources: g.Resources, shmem: g.Shmem,
				environ: g.Environ, mounts: g.Mounts, ports: g.PreopenPorts, bootstrap: g.BootstrapScript, deviceModel: g.DeviceModelId,
			})
			if err != nil {
				return out, err
			}
			out.KernelGroups = append(out.KernelGroups, kg)
		}
	}
	return out, nil
}

// recipeRequest converts the recipe of a create.
func recipeRequest(in gen.RecipeStartInput) (*recipeentity.Request, error) {
	out := &recipeentity.Request{RecipeID: entity.NewID[recipeentity.Kind](in.RecipeId)}
	if in.RevisionId != nil {
		out.RevisionID = new(entity.NewFieldID[recipeentity.RevisionKind](*in.RevisionId))
	}
	if in.ConfigurationId != nil {
		out.ConfigurationID = new(entity.NewFieldID[recipeentity.ConfigurationKind](*in.ConfigurationId))
	}
	if in.Inputs == nil {
		return out, nil
	}
	var err error
	out.Inputs, err = recipeapi.Inputs(recipeapi.Request{Type: session.Type(), Op: errcode.Create}, *in.Inputs)
	return out, err
}

// kernelGroupFields are the fields the top level of a create and a kernel group of it share.
type kernelGroupFields struct {
	role      string
	replicas  *int
	image     *openapi_types.UUID
	resources *[]gen.KernelGroupResourceSlotInput
	shmem     *gen.BinarySizeInput
	environ   *[]gen.KernelGroupEnvironInput
	mounts    *[]gen.KernelGroupVFolderMountInput
	ports     *[]int
	bootstrap *string
	// deviceModel is the requested device model.
	deviceModel *openapi_types.UUID
}

func kernelGroupInput(f kernelGroupFields) (session.KernelGroupInput, error) {
	out := session.KernelGroupInput{Role: f.role, ReplicaCount: int32Ptr(f.replicas), ImageID: idPtr[entity.ImageKind](f.image), BootstrapScript: f.bootstrap}
	out.DeviceModelID = idPtr[devicemodelentity.Kind](f.deviceModel)
	// An empty list is kept apart from one left out: it replaces that of a recipe.
	if f.ports != nil {
		out.PreopenPorts = make([]int32, 0, len(*f.ports))
	}
	if f.resources != nil {
		out.Resources = make([]session.SlotInput, 0, len(*f.resources))
		for _, r := range *f.resources {
			out.Resources = append(out.Resources, session.SlotInput{SlotName: r.SlotName, Quantity: r.Quantity})
		}
	}
	if f.shmem != nil {
		n, err := session.ParseSize(errcode.Create, f.shmem.Expr)
		if err != nil {
			return out, err
		}
		out.Shmem = &n
	}
	if f.environ != nil {
		for _, e := range *f.environ {
			out.Environ = append(out.Environ, session.EnvironInput{Key: e.Key, Value: e.Value})
		}
	}
	if f.mounts != nil {
		for _, m := range *f.mounts {
			perm, err := mountPermission(m.MountPermission)
			if err != nil {
				return out, err
			}
			out.Mounts = append(out.Mounts, session.MountInput{
				VFolderID: entity.NewID[entity.VFolderKind](m.VfolderId), Subpath: m.Subpath,
				MountDestination: m.MountDestination, Permission: perm,
			})
		}
	}
	if f.ports != nil {
		for _, p := range *f.ports {
			out.PreopenPorts = append(out.PreopenPorts, int32(p))
		}
	}
	return out, nil
}

func notAnEnumValue(what, v string) error {
	return sessionapi.InvalidInput(errcode.Create, fmt.Sprintf("%q is not a %s", v, what))
}

func sessionKind(t gen.SessionType) (session.Kind, error) {
	switch t {
	case gen.Interactive:
		return session.KindInteractive, nil
	case gen.Batch:
		return session.KindBatch, nil
	case gen.Inference:
		return session.KindInference, nil
	case gen.System:
		return session.KindSystem, nil
	}
	return "", notAnEnumValue("session type", string(t))
}

func createClusterMode(m gen.ClusterMode) (session.ClusterMode, error) {
	switch m {
	case gen.SingleNode:
		return session.SingleNode, nil
	case gen.MultiNode:
		return session.MultiNode, nil
	}
	return "", notAnEnumValue("cluster mode", string(m))
}

func agentSelectionPolicy(p gen.AgentSelectionPolicy) (session.AgentSelectionPolicy, error) {
	switch p {
	case gen.AgentSelectionPolicyStrict:
		return session.AgentStrict, nil
	case gen.AgentSelectionPolicyPreferred:
		return session.AgentPreferred, nil
	}
	return "", notAnEnumValue("agent selection policy", string(p))
}

func mountPermission(p *gen.VFolderMountPermission) (*string, error) {
	if p == nil {
		return nil, nil
	}
	var v string
	switch *p {
	case gen.ReadOnly:
		v = "ro"
	case gen.ReadWrite:
		v = "rw"
	case gen.None:
		return nil, sessionapi.InvalidInput(errcode.Create, "a mount permission none mounts nothing")
	default:
		return nil, notAnEnumValue("mount permission", string(*p))
	}
	return &v, nil
}

func orders(keys []gen.SessionOrderBy) ([]query.Order[session.OrderField], error) {
	var out []query.Order[session.OrderField]
	for _, k := range keys {
		for _, e := range []struct {
			d *gen.OrderDirection
			f session.OrderField
		}{
			{k.CreatedAt, session.OrderCreatedAt}, {k.Name, session.OrderName}, {k.Priority, session.OrderPriority},
			{k.RequestedStartsAt, session.OrderRequestedStartsAt}, {k.StartedAt, session.OrderStartedAt},
			{k.State, session.OrderState}, {k.TerminatedAt, session.OrderTerminatedAt}, {k.Tier, session.OrderTier},
			{k.UpdatedAt, session.OrderUpdatedAt},
		} {
			if e.d == nil {
				continue
			}
			d, err := restfilter.Direction(invalidSearch, *e.d)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[session.OrderField]{Field: e.f, Direction: d})
		}
	}
	return out, nil
}

func scopes(s gen.SessionScope) ([]session.Scope, error) {
	var out []session.Scope
	if s.DomainIds != nil {
		for _, id := range *s.DomainIds {
			out = append(out, session.DomainScope(entity.NewID[entity.DomainKind](id)))
		}
	}
	if s.ProjectIds != nil {
		for _, id := range *s.ProjectIds {
			out = append(out, session.ProjectScope(entity.NewID[entity.ProjectKind](id)))
		}
	}
	if s.UserIds != nil {
		for _, id := range *s.UserIds {
			out = append(out, session.UserScope(entity.NewID[entity.UserKind](id)))
		}
	}
	return out, nil
}

// idsOf returns the UUIDs of ids, never nil.
func idsOf[K entity.Kind](ids []entity.ID[K]) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}
