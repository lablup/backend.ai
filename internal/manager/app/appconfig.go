package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	appconfigsrest "github.com/lablup/backend.ai/internal/api/rest/appconfigs"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// appConfigSlot is the slot of the merged app config read (REST tag appconfigs). It reads
// through the store of the app config fragment slot.
type appConfigSlot struct {
	fragment *appConfigFragmentSlot
}

func (s *appConfigSlot) build(d storeDeps) error {
	fragment, err := slotOf[*appConfigFragmentSlot](d)
	if err != nil {
		return err
	}
	s.fragment = fragment
	return nil
}

func (s *appConfigSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	appconfigsrest.Mount(mux, baseURL, s.fragment.store, v)
}

func (s *appConfigSlot) connect(r *resolver.Resolver) error {
	if s.fragment == nil || s.fragment.store == nil {
		return errors.New("the app config fragment store is not built")
	}
	r.UseAppConfigs(s.fragment.store)
	return nil
}

func (*appConfigSlot) openPaths() []string {
	return []string{"POST " + apiPrefix + "/v2/app-configs/public/get"}
}
