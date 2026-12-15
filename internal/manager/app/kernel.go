package app

import (
	"net/http"

	kernelsrest "github.com/lablup/backend.ai/internal/api/rest/kernels"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// kernelSlot is the slot of the Kernel (REST tag kernels). It mounts the REST tag; its Ops are the session Ops.
type kernelSlot struct{ emptySlot }

func (kernelSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	kernelsrest.Mount(mux, baseURL, v)
}
