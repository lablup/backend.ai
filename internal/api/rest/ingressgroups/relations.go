package ingressgroupsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/rest/ingressgroups/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
)

// LinkDomainIngressGroup allows a domain to use an ingress group.
func (h *Handler) LinkDomainIngressGroup(ctx context.Context, req gen.LinkDomainIngressGroupRequestObject) (gen.LinkDomainIngressGroupResponseObject, error) {
	v, err := h.ops.LinkDomain(ctx, domainRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkDomainIngressGroup200JSONResponse(domainResponse(v)), nil
}

// UnlinkDomainIngressGroup stops a domain from using an ingress group.
func (h *Handler) UnlinkDomainIngressGroup(ctx context.Context, req gen.UnlinkDomainIngressGroupRequestObject) (gen.UnlinkDomainIngressGroupResponseObject, error) {
	v, err := h.ops.UnlinkDomain(ctx, domainRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkDomainIngressGroup200JSONResponse(domainResponse(v)), nil
}

// LinkProjectIngressGroup allows a project to use an ingress group.
func (h *Handler) LinkProjectIngressGroup(ctx context.Context, req gen.LinkProjectIngressGroupRequestObject) (gen.LinkProjectIngressGroupResponseObject, error) {
	v, err := h.ops.LinkProject(ctx, projectRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkProjectIngressGroup200JSONResponse(projectResponse(v)), nil
}

// UnlinkProjectIngressGroup stops a project from using an ingress group.
func (h *Handler) UnlinkProjectIngressGroup(ctx context.Context, req gen.UnlinkProjectIngressGroupRequestObject) (gen.UnlinkProjectIngressGroupResponseObject, error) {
	v, err := h.ops.UnlinkProject(ctx, projectRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkProjectIngressGroup200JSONResponse(projectResponse(v)), nil
}

func domainRelation(in gen.DomainIngressGroupPairInput) ingressgroup.DomainRelation {
	return ingressgroup.DomainRelation{HolderID: entity.NewID[entity.DomainKind](in.DomainId), IngressGroupID: entity.NewID[ingressgroupid.Kind](in.IngressGroupId)}
}

func projectRelation(in gen.ProjectIngressGroupPairInput) ingressgroup.ProjectRelation {
	return ingressgroup.ProjectRelation{HolderID: entity.NewID[entity.ProjectKind](in.ProjectId), IngressGroupID: entity.NewID[ingressgroupid.Kind](in.IngressGroupId)}
}

func domainResponse(v ingressgroup.DomainRelation) gen.DomainIngressGroup {
	return gen.DomainIngressGroup{DomainId: v.HolderID.UUID(), IngressGroupId: v.IngressGroupID.UUID()}
}

func projectResponse(v ingressgroup.ProjectRelation) gen.ProjectIngressGroup {
	return gen.ProjectIngressGroup{ProjectId: v.HolderID.UUID(), IngressGroupId: v.IngressGroupID.UUID()}
}
