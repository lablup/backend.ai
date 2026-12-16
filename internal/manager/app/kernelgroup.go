package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	kernelgroupsrest "github.com/lablup/backend.ai/internal/api/rest/kernelgroups"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	kernelgroupstore "github.com/lablup/backend.ai/internal/store/api/kernelgroup"
)

// kernelGroupSlot is the slot of the KernelGroup (REST tag kernelgroups): the store of the
// rows under a kernel group. The kernel group itself is read through the session store.
type kernelGroupSlot struct {
	emptySlot

	store *kernelgroupstore.Store
}

func (s *kernelGroupSlot) build(d storeDeps) error {
	store, err := kernelgroupstore.New(kernelgroupstore.Deps{
		Pools: d.pools, Gate: d.gate, Audit: audit.New(), Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *kernelGroupSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	kernelgroupsrest.Mount(mux, baseURL, s.store, v)
}

func (s *kernelGroupSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the kernel group store is not built")
	}
	r.UseKernelGroups(s.store)
	return nil
}
