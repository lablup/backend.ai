package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	sessionsrest "github.com/lablup/backend.ai/internal/api/rest/sessions"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/api/sessiontemplateapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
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
	export       *exportapi.Exporter
	recipes      *recipestore.Store
	ingresses    sessionsrest.IngressReader
}

func (s *sessionSlot) build(d storeDeps) error {
	store, err := sessionstore.New(sessionstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     d.audit,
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
	agents, err := slotOf[*agentSlot](d)
	if err != nil {
		return err
	}
	recipes, err := slotOf[*recipeSlot](d)
	if err != nil {
		return err
	}
	ingresses, err := slotOf[*ingressFrontendSlot](d)
	if err != nil {
		return err
	}
	s.ingresses = ingresses.store
	s.agents, s.idleCheckers, s.export, s.recipes = agents.store, checkers.store, d.export, recipes.store
	s.store = store
	s.ops = recipeapi.WithRecipes(sessiontemplateapi.WithTemplates(store, templates.store), recipes.store)
	return nil
}

func (s *sessionSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	sessionsrest.Mount(mux, baseURL, sessionsrest.Stores{Sessions: s.ops, Recipes: s.recipes, IdleCheckers: s.idleCheckers, Export: s.export, Ingresses: s.ingresses}, v)
}

func (s *sessionSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the session store is not built")
	}
	r.UseSessions(s.ops)
	return nil
}
