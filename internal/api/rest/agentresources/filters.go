package agentresourcesrest

import (
	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/rest/agentresources/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/agent"
)

// baseFilter converts the fields the three filters of the agent resource share.
func baseFilter(f gen.AgentResourceFilter) (agent.ResourceFilter, error) {
	status, err := restfilter.EnumFilter[gen.AgentStatus, agent.Status](agentapi.InvalidFilter, (*restfilter.EnumInput[gen.AgentStatus])(f.Status))
	if err != nil {
		return agent.ResourceFilter{}, err
	}
	return agent.ResourceFilter{
		FieldID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), SlotName: restfilter.String((*restfilter.StringInput)(f.SlotName)),
		AgentID: restfilter.UUID((*restfilter.UUIDInput)(f.AgentId)), ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
		Status: status, Schedulable: f.Schedulable,
		Capacity: restfilter.Decimal((*restfilter.DecimalInput)(f.Capacity)), Prereserved: restfilter.Decimal((*restfilter.DecimalInput)(f.Prereserved)),
		Reserved: restfilter.Decimal((*restfilter.DecimalInput)(f.Reserved)), Used: restfilter.Decimal((*restfilter.DecimalInput)(f.Used)),
	}, nil
}

func adminFilter(f gen.AdminAgentResourceFilter) (agent.ResourceFilter, error) {
	out, err := baseFilter(gen.AgentResourceFilter{
		AgentId: f.AgentId, Capacity: f.Capacity, Id: f.Id, Prereserved: f.Prereserved, Reserved: f.Reserved,
		ResourceGroupId: f.ResourceGroupId, Schedulable: f.Schedulable, SlotName: f.SlotName, Status: f.Status, Used: f.Used,
	})
	if err != nil {
		return out, err
	}
	if out.And, err = adminNested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = adminNested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = adminNested(f.NOT)
	return out, err
}

func adminNested(list *[]gen.AdminAgentResourceFilter) ([]agent.ResourceFilter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]agent.ResourceFilter, len(*list))
	for i, f := range *list {
		v, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func scopedFilter(f gen.ScopedAgentResourceFilter) (agent.ResourceFilter, error) {
	out, err := baseFilter(gen.AgentResourceFilter{
		AgentId: f.AgentId, Capacity: f.Capacity, Id: f.Id, Prereserved: f.Prereserved, Reserved: f.Reserved,
		ResourceGroupId: f.ResourceGroupId, Schedulable: f.Schedulable, SlotName: f.SlotName, Status: f.Status, Used: f.Used,
	})
	if err != nil {
		return out, err
	}
	if out.And, err = scopedNested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = scopedNested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = scopedNested(f.NOT)
	return out, err
}

func scopedNested(list *[]gen.ScopedAgentResourceFilter) ([]agent.ResourceFilter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]agent.ResourceFilter, len(*list))
	for i, f := range *list {
		v, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}
