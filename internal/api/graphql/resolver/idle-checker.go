package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/idlecheckerapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// idleCheckerTypeName is the GraphQL type name of an idle checker, the type name of its Relay
// id. idleCheckerBindingTypeName names the binding in the id of an unlink.
const (
	idleCheckerTypeName        = "IdleChecker"
	idleCheckerBindingTypeName = "IdleCheckerBinding"
)

func idleCheckerID(id uuid.UUID) entity.IdleCheckerID {
	return entity.NewID[entity.IdleCheckerKind](id)
}

func idleCheckerIDs(ids []uuid.UUID) []entity.IdleCheckerID {
	out := make([]entity.IdleCheckerID, len(ids))
	for i, id := range ids {
		out[i] = idleCheckerID(id)
	}
	return out
}

func gqlSessionTypes(in []string) []gen.SessionType {
	out := make([]gen.SessionType, len(in))
	for i, t := range in {
		out[i] = gen.SessionType(strings.ToUpper(t))
	}
	return out
}

func domainSessionTypes(in []gen.SessionType) []string {
	out := make([]string, len(in))
	for i, t := range in {
		out[i] = strings.ToLower(string(t))
	}
	return out
}

// idleCheckerNode converts an idle checker to its node. The schema has no field for the metric
// preset id, so `metricPreset` holds a node with only its id, which the resolver of the field
// replaces with the preset.
func idleCheckerNode(v idlechecker.IdleChecker) *gen.IdleChecker {
	out := &gen.IdleChecker{
		ID:                        compat.EncodeID(idleCheckerTypeName, v.ID),
		EntityID:                  v.ID.UUID(),
		Name:                      v.Name,
		Description:               v.Description,
		Type:                      v.Type,
		Settings:                  json.RawMessage(v.Settings.JSON()),
		TargetSessionTypes:        gqlSessionTypes(v.TargetSessionTypes),
		InitialGracePeriodSeconds: int(v.InitialGracePeriodSeconds),
		CreatedAt:                 v.CreatedAt,
		UpdatedAt:                 v.UpdatedAt,
	}
	if v.MetricPresetID != nil {
		out.MetricPreset = &gen.MetricPreset{EntityID: v.MetricPresetID.UUID()}
	}
	return out
}

func idleCheckerPayload(res query.Partial[entity.IdleCheckerID, idlechecker.IdleChecker]) *gen.PartialBulkIdleCheckerPayload {
	out := &gen.PartialBulkIdleCheckerPayload{
		Successes: make([]*gen.IdleChecker, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, idleCheckerNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: idlecheckerapi.FailureMessage(f.Err)})
	}
	return out
}

func idleCheckerPage(res query.Result[idlechecker.IdleChecker]) *gen.IdleCheckerPage {
	out := &gen.IdleCheckerPage{Items: make([]*gen.IdleChecker, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, idleCheckerNode(v))
	}
	return out
}

func idleCheckerCreateInput(in gen.CreateIdleCheckerInput) (idlechecker.CreateInput, error) {
	settings, err := json.Marshal(in.Settings)
	if err != nil {
		return idlechecker.CreateInput{}, idlecheckerapi.InvalidInput(errcode.Create, "settings is not JSON")
	}
	out := idlechecker.CreateInput{
		Name: in.Name, Description: in.Description, Type: in.Type, Settings: settings,
		TargetSessionTypes: domainSessionTypes(in.TargetSessionTypes), InitialGracePeriodSeconds: in.InitialGracePeriodSeconds,
	}
	if in.MetricPresetID != nil {
		id := metricPresetID(*in.MetricPresetID)
		out.MetricPresetID = &id
	}
	return out, nil
}

// idleCheckerUpdateInput converts an update input. A field that is nil or left out is omitted;
// a description and a metric preset sent as null are cleared.
func idleCheckerUpdateInput(in gen.UpdateIdleCheckerInput) (idlechecker.UpdateInput, error) {
	var out idlechecker.UpdateInput
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	if in.Type != nil {
		out.Type = patch.Set(*in.Type)
	}
	if in.Settings != nil {
		raw, err := json.Marshal(in.Settings)
		if err != nil {
			return out, idlecheckerapi.InvalidInput(errcode.Update, "settings is not JSON")
		}
		out.Settings = patch.Set(raw)
	}
	if in.TargetSessionTypes != nil {
		out.TargetSessionTypes = patch.Set(domainSessionTypes(in.TargetSessionTypes))
	}
	if in.InitialGracePeriodSeconds != nil {
		out.InitialGracePeriodSeconds = patch.Set(*in.InitialGracePeriodSeconds)
	}
	if v, ok := in.Description.ValueOK(); ok {
		out.Description = nullable(v)
	}
	if v, ok := in.MetricPresetID.ValueOK(); ok {
		if v == nil {
			out.MetricPresetID = patch.Null[entity.MetricPresetID]()
		} else {
			out.MetricPresetID = patch.Set(metricPresetID(*v))
		}
	}
	return out, nil
}

func idleCheckerOrders(keys []*gen.IdleCheckerOrderBy) []query.Order[idlechecker.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[idlechecker.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field idlechecker.OrderField
			dir   *gen.OrderDirection
		}{
			{idlechecker.OrderCreatedAt, k.CreatedAt}, {idlechecker.OrderUpdatedAt, k.UpdatedAt},
			{idlechecker.OrderName, k.Name}, {idlechecker.OrderType, k.Type},
		} {
			if e.dir != nil {
				out = append(out, query.Order[idlechecker.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func idleCheckerAdminFilter(f gen.AdminIdleCheckerFilter) (idlechecker.Filter, error) {
	out := idlechecker.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), Type: stringFilter(f.Type),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		Labels: entityLabelRelationFilter(f.Labels),
	}
	var err error
	if out.And, err = idleCheckerNestedFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = idleCheckerNestedFilters(f.Or); err != nil {
		return out, err
	}
	out.Not, err = idleCheckerNestedFilters(f.Not)
	return out, err
}

func idleCheckerNestedFilters(list []*gen.AdminIdleCheckerFilter) ([]idlechecker.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]idlechecker.Filter, len(list))
	for i, f := range list {
		c, err := idleCheckerAdminFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// idleCheckerNodes is the batch function of the IdleChecker loader: it reads the idle checkers
// of keys in one bulk get and answers one node per key, in the order of keys. One that is
// missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) idleCheckerNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.IdleCheckerID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, idleCheckerID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.IdleCheckers.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.IdleChecker, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = idleCheckerNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// loadIdleChecker returns the idle checker with the id through the node loader of the request,
// or nil when it is missing or unreadable.
func (r *Resolver) loadIdleChecker(ctx context.Context, id uuid.UUID) (*gen.IdleChecker, error) {
	loader, ok := r.loadersOf(ctx).nodes[idleCheckerTypeName]
	if !ok {
		return nil, nil
	}
	n, err := loader.Load(ctx, nodeKey{First: id})
	if err != nil {
		return nil, err
	}
	v, _ := n.(*gen.IdleChecker)
	return v, nil
}

// idleCheckerOf returns the idle checker a binding or a session check names in its stub.
func (r *Resolver) idleCheckerOf(ctx context.Context, stub *gen.IdleChecker) (*gen.IdleChecker, error) {
	if stub == nil {
		return nil, nil
	}
	return r.loadIdleChecker(ctx, stub.EntityID)
}

func scopeTypeOut(t idlechecker.ScopeType) gen.IdleCheckerScopeType {
	return gen.IdleCheckerScopeType(strings.ToUpper(string(t)))
}

// bindingNode converts a binding to its node. The schema has no field for the idle checker id,
// so `idleChecker` holds a node with only its id, which the resolver of the field replaces.
func bindingNode(b idlechecker.Binding) *gen.IdleCheckerBinding {
	return &gen.IdleCheckerBinding{
		ScopeType: scopeTypeOut(b.ScopeType), ScopeID: b.ScopeID, Enabled: b.Enabled,
		CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt,
		IdleChecker: &gen.IdleChecker{EntityID: b.IdleCheckerID.UUID()},
	}
}

func bindingNodes(res query.Partial[idlechecker.Pair, idlechecker.Binding]) []*gen.IdleCheckerBinding {
	out := make([]*gen.IdleCheckerBinding, 0, len(res.Successes))
	for _, b := range res.Successes {
		out = append(out, bindingNode(b))
	}
	return out
}

func bindingPurgedID(p idlechecker.Pair) string {
	return compat.EncodePairID(idleCheckerBindingTypeName, p.ScopeID, p.IdleCheckerID.UUID())
}

func bindingOrders(keys []*gen.IdleCheckerBindingOrderBy) []query.Order[idlechecker.BindingOrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[idlechecker.BindingOrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt != nil {
			out = append(out, query.Order[idlechecker.BindingOrderField]{Field: idlechecker.BindingOrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
		if k.UpdatedAt != nil {
			out = append(out, query.Order[idlechecker.BindingOrderField]{Field: idlechecker.BindingOrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		}
	}
	return out
}

// bindingsUnder is the resolver of the `idleCheckers` field of a scope of the type t: one page
// of its bindings. A scope the caller may not read in has an empty page.
func (r *Resolver) bindingsUnder(ctx context.Context, t idlechecker.ScopeType, id uuid.UUID, filter *gen.IdleCheckerBindingFilter, orderBy []*gen.IdleCheckerBindingOrderBy, limit, offset *int) (*gen.IdleCheckerBindingPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := idlechecker.ScopeListInput{ScopeType: t, Scopes: []uuid.UUID{id}, Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = idlechecker.BindingFilter{Enabled: filter.Enabled, CreatedAt: timeFilter(filter.CreatedAt), UpdatedAt: timeFilter(filter.UpdatedAt)}
	}
	if orderBy != nil {
		in.Order = bindingOrders(orderBy)
	}
	lists, err := r.IdleCheckers.ListUnderScopes(ctx, in)
	if err != nil {
		return nil, err
	}
	out := &gen.IdleCheckerBindingPage{Items: []*gen.IdleCheckerBinding{}}
	if len(lists) == 0 {
		return out, nil
	}
	res := lists[0].Page
	out.TotalCount = res.Total
	for _, b := range res.Items {
		out.Items = append(out.Items, bindingNode(b))
	}
	return out, nil
}

func phaseOut(p idlechecker.Phase) gen.IdleCheckPhase {
	return gen.IdleCheckPhase(strings.ToUpper(string(p)))
}

// sessionCheckNode converts a check to its node, with the stub of its idle checker as
// bindingNode does.
func sessionCheckNode(c idlechecker.SessionCheck) *gen.SessionIdleCheck {
	out := &gen.SessionIdleCheck{
		LastStatus: phaseOut(c.LastStatus), LastMessage: c.LastMessage, ExpireAt: c.ExpireAt, IsManual: c.IsManual,
		UpdatedAt: c.UpdatedAt, IdleChecker: &gen.IdleChecker{EntityID: c.IdleCheckerID.UUID()},
	}
	if c.ManuallyTriggeredBy != nil {
		id := c.ManuallyTriggeredBy.UUID()
		out.ManuallyTriggeredBy = &id
	}
	return out
}

func sessionPairs(in []*gen.SessionIdleCheckTargetInput) []idlechecker.SessionPair {
	out := make([]idlechecker.SessionPair, len(in))
	for i, t := range in {
		out[i] = idlechecker.SessionPair{SessionID: entity.NewID[entity.SessionKind](t.SessionID), IdleCheckerID: idleCheckerID(t.IdleCheckerID)}
	}
	return out
}

func sessionCheckResult(res query.Partial[idlechecker.SessionPair, idlechecker.SessionCheck]) ([]*gen.SessionIdleCheck, []*gen.SessionIdleCheckTargetFailure) {
	ok := make([]*gen.SessionIdleCheck, 0, len(res.Successes))
	for _, c := range res.Successes {
		ok = append(ok, sessionCheckNode(c))
	}
	failed := make([]*gen.SessionIdleCheckTargetFailure, 0, len(res.Failed))
	for _, f := range res.Failed {
		failed = append(failed, &gen.SessionIdleCheckTargetFailure{
			SessionID: f.ID.SessionID.UUID(), IdleCheckerID: f.ID.IdleCheckerID.UUID(), Message: idlecheckerapi.FailureMessage(f.Err),
		})
	}
	return ok, failed
}

// sessionChecksOf is the resolver of `Session.idleChecks`: one page of the checks of the session.
func (r *Resolver) sessionChecksOf(ctx context.Context, sessionID uuid.UUID, limit, offset *int) (*gen.SessionIdleCheckPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	res, err := sessionapi.IdleChecksOf(ctx, r.IdleCheckers, idlechecker.SessionCheckListInput{
		Sessions: []entity.SessionID{entity.NewID[entity.SessionKind](sessionID)}, Page: page, Skip: pageSkip(ctx),
	})
	if err != nil {
		return nil, err
	}
	out := &gen.SessionIdleCheckPage{Items: make([]*gen.SessionIdleCheck, 0, len(res.Items)), TotalCount: res.Total}
	for _, c := range res.Items {
		out.Items = append(out.Items, sessionCheckNode(c))
	}
	return out, nil
}
