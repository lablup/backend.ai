package app

import (
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	executionenvironmentsrest "github.com/lablup/backend.ai/internal/api/rest/executionenvironments"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	executionenvironmentstore "github.com/lablup/backend.ai/internal/store/api/executionenvironment"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// executionEnvironmentSlot is the slot of the ExecutionEnvironment (REST tag execution-environments).
type executionEnvironmentSlot struct {
	emptySlot
	store *executionenvironmentstore.Store
}

func (s *executionEnvironmentSlot) build(d storeDeps) error {
	store, err := executionenvironmentstore.New(executionenvironmentstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *executionEnvironmentSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	executionenvironmentsrest.Mount(mux, baseURL, s.store, v)
}

func (s *executionEnvironmentSlot) connect(r *resolver.Resolver) error {
	r.UseExecutionEnvironments(s.store)
	return nil
}
