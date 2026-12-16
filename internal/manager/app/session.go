package app

import (
	"context"
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	sessionsrest "github.com/lablup/backend.ai/internal/api/rest/sessions"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/api/sessiontemplateapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	agentstore "github.com/lablup/backend.ai/internal/store/api/agent"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// sessionSlot is the slot of the Session (REST tag sessions): the session store, and the
// session Ops of the REST handler and the GraphQL resolver, whose create reads the session
// template of a request.
type sessionSlot struct {
	emptySlot
	store *sessionstore.Store
	ops   sessionapi.Ops

	agents       capability.Getter[entity.AgentID, agent.Agent]
	idleCheckers sessionapi.SessionCheckLister
}

func (s *sessionSlot) build(d storeDeps) error {
	store, err := sessionstore.New(sessionstore.Deps{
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
	templates, err := slotOf[*sessionTemplateSlot](d)
	if err != nil {
		return err
	}
	checkers, err := slotOf[*idleCheckerSlot](d)
	if err != nil {
		return err
	}
	s.agents, s.idleCheckers = lazyAgents{deps: d}, checkers.store
	s.store = store
	s.ops = sessiontemplateapi.WithTemplates(store, templates.store)
	return nil
}

// lazyAgents reads the agent store when a request needs it, so the build of the session slot
// does not depend on the agent slot: the agent slot may depend on the session slot.
type lazyAgents struct{ deps storeDeps }

func (l lazyAgents) store() (*agentstore.Store, error) {
	a, err := slotOf[*agentSlot](l.deps)
	if err != nil {
		return nil, err
	}
	return a.store, nil
}

func (l lazyAgents) Get(ctx context.Context, id entity.AgentID) (agent.Agent, error) {
	st, err := l.store()
	if err != nil {
		return agent.Agent{}, err
	}
	return st.Get(ctx, id)
}

func (l lazyAgents) BulkGet(ctx context.Context, ids []entity.AgentID) (query.Partial[entity.AgentID, agent.Agent], error) {
	st, err := l.store()
	if err != nil {
		return query.Partial[entity.AgentID, agent.Agent]{}, err
	}
	return st.BulkGet(ctx, ids)
}

func (s *sessionSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	sessionsrest.Mount(mux, baseURL, sessionsrest.Stores{Sessions: s.ops, Agents: s.agents, IdleCheckers: s.idleCheckers}, v)
}

func (s *sessionSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the session store is not built")
	}
	r.UseSessions(s.ops)
	return nil
}
