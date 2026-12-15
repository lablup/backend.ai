package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	imagesrest "github.com/lablup/backend.ai/internal/api/rest/images"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	imagestore "github.com/lablup/backend.ai/internal/store/api/image"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// imageSlot is the slot of the Image (REST tag images): the image store, the REST tag and
// the Ops of the resolver.
type imageSlot struct {
	emptySlot
	store *imagestore.Store
}

func (s *imageSlot) build(d storeDeps) error {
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
	s.store = st
	return nil
}

func (s *imageSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	imagesrest.Mount(mux, baseURL, s.store, v)
}

func (s *imageSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the image store is not built")
	}
	r.UseImages(s.store)
	return nil
}
