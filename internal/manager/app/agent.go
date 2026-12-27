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
// resources too, and the agent Ops of the GraphQL resolver. The images, kernels and sessions of an
// agent are read through the image, kernel and session slots, which mount reads once every slot
// is built: the build of the agent slot depends on no other slot.
type agentSlot struct {
	emptySlot

	store *agentstore.Store
	deps  storeDeps
}

func (s *agentSlot) build(d storeDeps) error {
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
	s.store, s.deps = store, d
	return nil
}

// agentPeers are the slots the REST tag of the agents reads next to the agent store.
type agentPeers struct {
	images   *imageSlot
	kernels  *kernelSlot
	sessions *sessionSlot
}

func (s *agentSlot) peers() (agentPeers, error) {
	images, err := slotOf[*imageSlot](s.deps)
	if err != nil {
		return agentPeers{}, err
	}
	kernels, err := slotOf[*kernelSlot](s.deps)
	if err != nil {
		return agentPeers{}, err
	}
	sessions, err := slotOf[*sessionSlot](s.deps)
	if err != nil {
		return agentPeers{}, err
	}
	return agentPeers{images: images, kernels: kernels, sessions: sessions}, nil
}

func (s *agentSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	p, err := s.peers()
	if err != nil {
		// Every slot is built before mount runs, so a slot that is missing is a slot list that
		// leaves out an entity the agent tag needs.
		panic("mount the agent tag: " + err.Error())
	}
	agentsrest.Mount(mux, baseURL, agentsrest.Stores{Agents: s.store, Images: p.images.store, Kernels: p.kernels.store, Sessions: p.sessions.ops, Recipes: p.sessions.recipes}, v)
}

func (s *agentSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the agent store is not built")
	}
	r.UseAgents(s.store)
	return nil
}
