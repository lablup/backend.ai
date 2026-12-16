package app

import (
	"net/http"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	agentresourcesrest "github.com/lablup/backend.ai/internal/api/rest/agentresources"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// agentResourceSlot is the slot of the AgentResource (REST tag agent-resources). The agent
// resources are read through the agent store, so the slot builds nothing and mounts the tag.
type agentResourceSlot struct {
	emptySlot

	agents *agentSlot
}

func (s *agentResourceSlot) build(d storeDeps) error {
	agents, err := slotOf[*agentSlot](d)
	if err != nil {
		return err
	}
	s.agents = agents
	return nil
}

func (s *agentResourceSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	agentresourcesrest.Mount(mux, baseURL, agentapi.Stores{Agents: s.agents.store}, v)
}
