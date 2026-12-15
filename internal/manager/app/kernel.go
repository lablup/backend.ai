package app

import (
	"net/http"

	kernelsrest "github.com/lablup/backend.ai/internal/api/rest/kernels"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// kernelSlot is the slot of the Kernel (REST tag kernels). Its Ops are the session store: the
// kernel is read under the session. GetKernel answers; the search answers 501 (not implemented).
type kernelSlot struct {
	emptySlot
	sessions *sessionSlot
}

func (s *kernelSlot) build(d storeDeps) error {
	sessions, err := slotOf[*sessionSlot](d)
	if err != nil {
		return err
	}
	s.sessions = sessions
	return nil
}

func (s *kernelSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	kernelsrest.Mount(mux, baseURL, s.sessions.store, v)
}
