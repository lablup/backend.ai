package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	kernelsrest "github.com/lablup/backend.ai/internal/api/rest/kernels"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	kernelstore "github.com/lablup/backend.ai/internal/store/api/kernel"
)

// kernelSlot is the slot of the Kernel (REST tag kernels). The get of a kernel is read through
// the session store, which reads the kernel under its session; the kernel store serves the searches.
type kernelSlot struct {
	emptySlot
	sessions *sessionSlot
	store    *kernelstore.Store
}

func (s *kernelSlot) build(d storeDeps) error {
	sessions, err := slotOf[*sessionSlot](d)
	if err != nil {
		return err
	}
	store, err := kernelstore.New(kernelstore.Deps{Pools: d.pools, Gate: d.gate, Audit: audit.New(), Positions: d.positions})
	if err != nil {
		return err
	}
	s.sessions, s.store = sessions, store
	return nil
}

func (s *kernelSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	kernelsrest.Mount(mux, baseURL, kernelsrest.Stores{Sessions: s.sessions.store, Kernels: s.store}, v)
}

func (s *kernelSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the kernel store is not built")
	}
	r.UseKernels(s.store)
	return nil
}
