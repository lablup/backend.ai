package app

import (
	"net/http"

	kernelgroupsrest "github.com/lablup/backend.ai/internal/api/rest/kernelgroups"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// kernelGroupSlot is the slot of the KernelGroup (REST tag kernelgroups). It mounts the REST tag; its Ops are the session Ops.
type kernelGroupSlot struct{ emptySlot }

func (kernelGroupSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	kernelgroupsrest.Mount(mux, baseURL, v)
}
