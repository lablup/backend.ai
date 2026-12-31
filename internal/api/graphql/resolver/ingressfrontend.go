package resolver

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/ingressfrontendapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ingressFrontendResolvers is the part of the Resolver the IngressFrontend resolvers read: its
// Ops field.
type ingressFrontendResolvers struct {
	// Frontends runs the operations of the ingress frontend.
	Frontends ingressfrontendapi.Ops
}

// ingressTypeName is the GraphQL type name of an ingress, the type name of its Relay id.
const ingressTypeName = "Ingress"

func (*ingressFrontendResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[ingressTypeName] = dataloadgen.NewLoader(r.ingressNodes, opts...)
}

// UseIngressFrontends gives the resolver the Ops of the ingress frontends.
func (r *Resolver) UseIngressFrontends(ops ingressfrontendapi.Ops) { r.Frontends = ops }

func ingressFrontendID(id uuid.UUID) ingressfrontendid.FrontendID {
	return entity.NewFieldID[ingressfrontendid.Kind](id)
}

func deploymentIngressCreate(of uuid.UUID, in gen.CreateDeploymentIngressInput) ingressfrontend.CreateIngressInput {
	out := ingressfrontend.CreateIngressInput{
		DeploymentID: deploymentID(of), TargetPort: in.TargetPort,
		Frontends: make([]ingressfrontend.CreateInput, 0, len(in.Frontends)),
	}
	for _, f := range in.Frontends {
		out.Frontends = append(out.Frontends, ingressFrontendInput(*f))
	}
	return out
}

func ingressFrontendCreate(of uuid.UUID, in gen.CreateIngressFrontendInput) ingressfrontend.CreateInput {
	out := ingressFrontendInput(in)
	out.IngressID = entity.NewID[ingress.Kind](of)
	return out
}

func sessionIngressCreate(of uuid.UUID, in gen.CreateSessionIngressInput) ingressfrontend.CreateSessionIngressInput {
	out := ingressfrontend.CreateSessionIngressInput{SessionID: entity.NewID[entity.SessionKind](of), AppName: in.AppName}
	if in.Frontends != nil {
		out.Frontends = make([]ingressfrontend.CreateInput, 0, len(in.Frontends))
		for _, f := range in.Frontends {
			out.Frontends = append(out.Frontends, ingressFrontendInput(*f))
		}
	}
	return out
}

func ingressFrontendInput(in gen.CreateIngressFrontendInput) ingressfrontend.CreateInput {
	out := ingressfrontend.CreateInput{
		GroupID:   ingressGatewayGroupID(in.IngressGatewayGroupID),
		Subdomain: in.Subdomain, Port: in.Port,
	}
	if in.PortEnforcement != nil {
		out.Enforcement = ingressfrontend.PortEnforcement(strings.ToLower(string(*in.PortEnforcement)))
	}
	return out
}

func ingressFrontendUpdate(id uuid.UUID, in gen.UpdateIngressFrontendInput) ingressfrontend.UpdateInput {
	out := ingressfrontend.UpdateInput{ID: ingressFrontendID(id), Subdomain: in.Subdomain, Port: in.Port}
	if in.PortEnforcement != nil {
		out.Enforcement = ingressfrontend.PortEnforcement(strings.ToLower(string(*in.PortEnforcement)))
	}
	return out
}

func ingressFrontendMove(id uuid.UUID, in gen.MoveIngressFrontendInput) ingressfrontend.MoveInput {
	out := ingressfrontend.MoveInput{
		ID: ingressFrontendID(id), GroupID: ingressGatewayGroupID(in.IngressGatewayGroupID), Subdomain: in.Subdomain, Port: in.Port,
	}
	if in.PortEnforcement != nil {
		out.Enforcement = ingressfrontend.PortEnforcement(strings.ToLower(string(*in.PortEnforcement)))
	}
	return out
}

// ingressFrontendInputError names the fields of an error of a write as the GraphQL inputs do.
func ingressFrontendInputError(err error) error {
	var fields entityext.FieldErrors
	if errors.As(err, &fields) {
		for i := range fields {
			// The list of a create of a deployment or of a session.
			if rest, ok := strings.CutPrefix(fields[i].Path, "ingress_frontends"); ok {
				fields[i].Path = "ingressFrontends" + strings.Replace(rest, ".app_name", ".appName", 1)
			}
			for _, names := range [][2]string{{"ingress_gateway_group_id", "ingressGatewayGroupId"}, {"target_port", "targetPort"}, {"app_name", "appName"}} {
				if head, ok := strings.CutSuffix(fields[i].Path, names[0]); ok {
					fields[i].Path = head + names[1]
				}
			}
		}
	}
	return err
}

func ingressFrontendNode(v ingressfrontend.FrontendInfo) *gen.IngressFrontend {
	out := &gen.IngressFrontend{
		FieldID:                    v.ID.UUID(),
		IngressID:                  v.IngressID.UUID(),
		EntityType:                 string(v.Target.Type),
		EntityID:                   v.Target.UUID,
		AppName:                    v.AppName,
		TargetPort:                 v.TargetPort,
		IngressGatewayGroupID:      v.Group.ID.UUID(),
		IngressGatewayGroupName:    v.Group.Name,
		IngressGatewayGroupPurpose: gen.IngressGatewayGroupPurpose(strings.ToUpper(string(v.Group.Purpose))),
		IngressGatewayGroupNetwork: gen.IngressGatewayGroupNetwork(strings.ToUpper(string(v.Group.Network))),
		Subdomain:                  v.Subdomain,
		Port:                       v.Port,
		URL:                        v.URL,
		State:                      gen.IngressFrontendState(strings.ToUpper(string(v.State))),
		FailureReason:              v.FailureReason,
		ChangedAt:                  v.ChangedAt,
		CreatedAt:                  v.CreatedAt,
		UpdatedAt:                  v.UpdatedAt,
	}
	if g := v.Gateway; g != nil {
		out.IngressGateway = &gen.IngressFrontendIngressGateway{EntityID: g.ID.UUID(), Kind: g.Kind, ExecutionEnvironmentID: g.EnvironmentID.UUID()}
	}
	if p := v.Previous; p != nil {
		out.PreviousAddress = &gen.IngressFrontendPreviousAddress{
			IngressGatewayGroupID: p.IngressGatewayGroupID.UUID(), IngressGatewayGroupName: p.GroupName,
			IngressGatewayGroupPurpose: gen.IngressGatewayGroupPurpose(strings.ToUpper(string(p.Purpose))), Subdomain: p.Subdomain, Port: p.Port,
		}
	}
	return out
}

func ingressFrontendSearch(ctx context.Context, f *gen.IngressFrontendFilter, orderBy []*gen.IngressFrontendOrderBy, args pageinput.Args) (ingressfrontend.SearchInput, error) {
	var in ingressfrontend.SearchInput
	p, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page, in.Skip, in.Order = p, pageSkip(ctx), ingressFrontendOrders(orderBy)
	if f == nil {
		return in, nil
	}
	in.Filter = ingressfrontend.Filter{
		ID:                    uuidFilter(f.FieldID),
		IngressGatewayGroupID: uuidFilter(f.IngressGatewayGroupID),
		Subdomain:             stringFilter(f.Subdomain),
		Port:                  intFilter(f.Port),
		CreatedAt:             timeFilter(f.CreatedAt),
		EntityType:            stringFilter(f.EntityType),
	}
	if s := f.State; s != nil {
		in.Filter.State = enumFilter[gen.IngressFrontendState, ingressfrontend.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if p := f.IngressGatewayGroupPurpose; p != nil {
		in.Filter.IngressGatewayGroupPurpose = enumFilter[gen.IngressGatewayGroupPurpose, ingressfrontend.GroupPurpose](p.Equals, p.NotEquals, p.In, p.NotIn)
	}
	return in, nil
}

func ingressFrontendOrders(keys []*gen.IngressFrontendOrderBy) []query.Order[ingressfrontend.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[ingressfrontend.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field ingressfrontend.OrderField
			dir   *gen.OrderDirection
		}{
			{ingressfrontend.OrderCreatedAt, k.CreatedAt}, {ingressfrontend.OrderSubdomain, k.Subdomain},
			{ingressfrontend.OrderPort, k.Port}, {ingressfrontend.OrderState, k.State},
		} {
			if e.dir != nil {
				out = append(out, query.Order[ingressfrontend.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func ingressFrontendPage(res query.Result[ingressfrontend.FrontendInfo]) *gen.IngressFrontendPage {
	out := &gen.IngressFrontendPage{Items: make([]*gen.IngressFrontend, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, ingressFrontendNode(v))
	}
	return out
}

func ingressNode(v ingressfrontend.Ingress) *gen.Ingress {
	out := &gen.Ingress{
		ID: compat.EncodeID(ingressTypeName, v.ID), EntityID: v.ID.UUID(), TargetEntityType: string(v.Target.Type), TargetEntityID: v.Target.UUID,
		AppName: v.AppName, TargetPort: v.TargetPort, Frontends: make([]*gen.IngressFrontend, 0, len(v.Frontends)),
	}
	for _, f := range v.Frontends {
		out.Frontends = append(out.Frontends, ingressFrontendNode(f))
	}
	return out
}

func ingressSearch(ctx context.Context, f ingressfrontend.IngressFilter, orderBy []*gen.IngressOrderBy, args pageinput.Args) (ingressfrontend.IngressSearchInput, error) {
	var in ingressfrontend.IngressSearchInput
	p, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page, in.Skip, in.Filter = p, pageSkip(ctx), f
	for _, k := range orderBy {
		if k.CreatedAt != nil {
			in.Order = append(in.Order, query.Order[ingressfrontend.IngressOrderField]{Field: ingressfrontend.IngressOrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return in, nil
}

func ingressFilter(f *gen.IngressFilter) ingressfrontend.IngressFilter {
	if f == nil {
		return ingressfrontend.IngressFilter{}
	}
	return ingressfrontend.IngressFilter{
		TargetEntityType: stringFilter(f.TargetEntityType), AppName: stringFilter(f.AppName),
		TargetPort: intFilter(f.TargetPort), CreatedAt: timeFilter(f.CreatedAt),
	}
}

func adminIngressFilter(f *gen.AdminIngressFilter) ingressfrontend.IngressFilter {
	if f == nil {
		return ingressfrontend.IngressFilter{}
	}
	out := ingressFilter(&gen.IngressFilter{TargetEntityType: f.TargetEntityType, AppName: f.AppName, TargetPort: f.TargetPort, CreatedAt: f.CreatedAt})
	for _, sub := range f.And {
		out.And = append(out.And, adminIngressFilter(sub))
	}
	for _, sub := range f.Or {
		out.Or = append(out.Or, adminIngressFilter(sub))
	}
	for _, sub := range f.Not {
		out.Not = append(out.Not, adminIngressFilter(sub))
	}
	return out
}

func ingressPage(res query.Result[ingressfrontend.Ingress]) *gen.IngressPage {
	out := &gen.IngressPage{Items: make([]*gen.Ingress, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, ingressNode(v))
	}
	return out
}

// ingressNodes is the batch function of the Ingress loader: it reads the ingresses of keys in one
// bulk get. A key whose ingress is missing or unreadable answers nil.
func (r *Resolver) ingressNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []ingress.IngressID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, entity.NewID[ingress.Kind](k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.Frontends.BulkGetIngresses(ctx, want)
	if err != nil {
		return out, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Ingress, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = ingressNode(v)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

// ingressOf is the ingress of the id through the Ingress loader of the request, so the ingresses
// of a page are read together. It is nil when the acting user may not read it.
func (r *Resolver) ingressOf(ctx context.Context, id uuid.UUID) (*gen.Ingress, error) {
	n, err := r.loadersOf(ctx).nodes[ingressTypeName].Load(ctx, nodeKey{First: id})
	if err != nil {
		return nil, err
	}
	v, _ := n.(*gen.Ingress)
	return v, nil
}
