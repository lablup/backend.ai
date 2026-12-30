package resolver

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/ingressfrontendapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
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

// UseIngressFrontends gives the resolver the Ops of the ingress frontends.
func (r *Resolver) UseIngressFrontends(ops ingressfrontendapi.Ops) { r.Frontends = ops }

func ingressFrontendID(id uuid.UUID) ingressfrontendid.FrontendID {
	return entity.NewFieldID[ingressfrontendid.Kind](id)
}

func ingressFrontendCreate(deployment uuid.UUID, in gen.CreateIngressFrontendInput) ingressfrontend.CreateInput {
	out := ingressfrontend.CreateInput{
		DeploymentID: deploymentID(deployment), GroupID: ingressGatewayGroupID(in.IngressGatewayGroupID),
		TargetPort: in.TargetPort, Subdomain: in.Subdomain, Port: in.Port,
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

// ingressFrontendInputError names the fields of an error of a write as the GraphQL inputs do.
func ingressFrontendInputError(err error) error {
	var fields entityext.FieldErrors
	if errors.As(err, &fields) {
		for i := range fields {
			if fields[i].Path == "target_port" {
				fields[i].Path = "targetPort"
			}
		}
	}
	return err
}

func ingressFrontendNode(v ingressfrontend.FrontendInfo) *gen.IngressFrontend {
	return &gen.IngressFrontend{
		FieldID:                    v.ID.UUID(),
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
