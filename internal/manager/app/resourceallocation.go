package app

import (
	"net/http"

	resourceallocationsrest "github.com/lablup/backend.ai/internal/api/rest/resourceallocations"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// resourceAllocationSlot is the slot of the ResourceAllocation (REST tag resourceallocations). It mounts the REST tag; its Ops are the session Ops.
type resourceAllocationSlot struct{ emptySlot }

func (resourceAllocationSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	resourceallocationsrest.Mount(mux, baseURL, v)
}
