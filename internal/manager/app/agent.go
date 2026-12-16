package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	agentsrest "github.com/lablup/backend.ai/internal/api/rest/agents"
	"github.com/lablup/backend.ai/internal/api/validate"
	agentstore "github.com/lablup/backend.ai/internal/store/api/agent"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// agentSlot is the slot of the Agent (REST tag agents): the agent store, which holds the agent
// resources too, and the agent Ops of the GraphQL resolver. The images of an agent are read
// through the image store.
type agentSlot struct {
	emptySlot

	store    *agentstore.Store
	images   *imageSlot
	kernels  *kernelSlot
	sessions *sessionSlot
}

func (s *agentSlot) build(d storeDeps) error {
	images, err := slotOf[*imageSlot](d)
	if err != nil {
		return err
	}
	kernels, err := slotOf[*kernelSlot](d)
	if err != nil {
		return err
	}
	sessions, err := slotOf[*sessionSlot](d)
	if err != nil {
		return err
	}
	store, err := agentstore.New(agentstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
	})
	if err != nil {
		return err
	}
	s.store, s.images, s.kernels, s.sessions = store, images, kernels, sessions
	return nil
}

func (s *agentSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	agentsrest.Mount(mux, baseURL, agentsrest.Stores{Agents: s.store, Images: s.images.store, Kernels: s.kernels.store, Sessions: s.sessions.ops}, v)
}

func (s *agentSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the agent store is not built")
	}
	r.UseAgents(s.store)
	return nil
}
