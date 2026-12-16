package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/imageapi"
	imagesrest "github.com/lablup/backend.ai/internal/api/rest/images"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	scanstore "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespacescan"
	imagestore "github.com/lablup/backend.ai/internal/store/api/image"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// imageSlot is the slot of the Image (REST tag images): the image store, the REST tag and
// the Ops of the resolver.
type imageSlot struct {
	emptySlot
	store *imagestore.Store
	scans *scanstore.Store
	set   *slotSet
}

func (s *imageSlot) build(d storeDeps) error {
	scans, err := slotOf[*containerRegistryNamespaceScanSlot](d)
	if err != nil {
		return err
	}
	st, err := imagestore.New(imagestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
	})
	if err != nil {
		return err
	}
	s.store, s.scans, s.set = st, scans.store, d.slots
	return nil
}

// agentStore is the store of the agent slot. The agent slot builds after this one, so it is read
// when the routes are mounted.
func (s *imageSlot) agentStore() imageapi.InstalledAgentsOps {
	if s.set == nil {
		return nil
	}
	for _, sl := range s.set.slots {
		if a, ok := sl.(*agentSlot); ok && a.store != nil {
			return a.store
		}
	}
	return nil
}

func (s *imageSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	imagesrest.Mount(mux, baseURL, imagesrest.Ops{Images: s.store, Scans: s.scans, Agents: s.agentStore()}, v)
}

func (s *imageSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the image store is not built")
	}
	r.UseImages(s.store)
	return nil
}
