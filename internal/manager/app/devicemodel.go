package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	devicemodelsrest "github.com/lablup/backend.ai/internal/api/rest/devicemodels"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	devicemodelstore "github.com/lablup/backend.ai/internal/store/api/devicemodel"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// deviceModelSlot is the slot of the DeviceModel (REST tag device-models).
type deviceModelSlot struct {
	emptySlot

	store *devicemodelstore.Store
}

func (s *deviceModelSlot) build(d storeDeps) error {
	store, err := devicemodelstore.New(devicemodelstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Positions: d.positions,
		Graph:     graph.New(),
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *deviceModelSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	devicemodelsrest.Mount(mux, baseURL, s.store, v)
}

func (s *deviceModelSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the device model store is not built")
	}
	r.UseDeviceModels(s.store)
	return nil
}
