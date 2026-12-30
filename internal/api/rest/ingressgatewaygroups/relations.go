package ingressgatewaygroupsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/rest/ingressgatewaygroups/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
)

// LinkDomainIngressGatewayGroup allows a domain to use an ingress gateway group.
func (h *Handler) LinkDomainIngressGatewayGroup(ctx context.Context, req gen.LinkDomainIngressGatewayGroupRequestObject) (gen.LinkDomainIngressGatewayGroupResponseObject, error) {
	v, err := h.ops.LinkDomain(ctx, domainRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkDomainIngressGatewayGroup200JSONResponse(domainResponse(v)), nil
}

// UnlinkDomainIngressGatewayGroup stops a domain from using an ingress gateway group.
func (h *Handler) UnlinkDomainIngressGatewayGroup(ctx context.Context, req gen.UnlinkDomainIngressGatewayGroupRequestObject) (gen.UnlinkDomainIngressGatewayGroupResponseObject, error) {
	v, err := h.ops.UnlinkDomain(ctx, domainRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkDomainIngressGatewayGroup200JSONResponse(domainResponse(v)), nil
}

// LinkProjectIngressGatewayGroup allows a project to use an ingress gateway group.
func (h *Handler) LinkProjectIngressGatewayGroup(ctx context.Context, req gen.LinkProjectIngressGatewayGroupRequestObject) (gen.LinkProjectIngressGatewayGroupResponseObject, error) {
	v, err := h.ops.LinkProject(ctx, projectRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkProjectIngressGatewayGroup200JSONResponse(projectResponse(v)), nil
}

// UnlinkProjectIngressGatewayGroup stops a project from using an ingress gateway group.
func (h *Handler) UnlinkProjectIngressGatewayGroup(ctx context.Context, req gen.UnlinkProjectIngressGatewayGroupRequestObject) (gen.UnlinkProjectIngressGatewayGroupResponseObject, error) {
	v, err := h.ops.UnlinkProject(ctx, projectRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkProjectIngressGatewayGroup200JSONResponse(projectResponse(v)), nil
}

func domainRelation(in gen.DomainIngressGatewayGroupPairInput) ingressgatewaygroup.DomainRelation {
	return ingressgatewaygroup.DomainRelation{HolderID: entity.NewID[entity.DomainKind](in.DomainId), IngressGatewayGroupID: entity.NewID[ingressgatewaygroupid.Kind](in.IngressGatewayGroupId)}
}

func projectRelation(in gen.ProjectIngressGatewayGroupPairInput) ingressgatewaygroup.ProjectRelation {
	return ingressgatewaygroup.ProjectRelation{HolderID: entity.NewID[entity.ProjectKind](in.ProjectId), IngressGatewayGroupID: entity.NewID[ingressgatewaygroupid.Kind](in.IngressGatewayGroupId)}
}

func domainResponse(v ingressgatewaygroup.DomainRelation) gen.DomainIngressGatewayGroup {
	return gen.DomainIngressGatewayGroup{DomainId: v.HolderID.UUID(), IngressGatewayGroupId: v.IngressGatewayGroupID.UUID()}
}

func projectResponse(v ingressgatewaygroup.ProjectRelation) gen.ProjectIngressGatewayGroup {
	return gen.ProjectIngressGatewayGroup{ProjectId: v.HolderID.UUID(), IngressGatewayGroupId: v.IngressGatewayGroupID.UUID()}
}
