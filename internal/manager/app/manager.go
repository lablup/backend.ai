package app

import (
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	managerrest "github.com/lablup/backend.ai/internal/api/rest/manager"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/buildinfo"
)

// managerSlot is the slot of the manager version read (REST tag manager). It holds no store:
// the version and the commit come from the build.
type managerSlot struct {
	emptySlot

	info buildinfo.Info
}

func (s *managerSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	managerrest.Mount(mux, baseURL, s.info, v)
}

func (s *managerSlot) connect(r *resolver.Resolver) error {
	r.UseManager(s.info)
	return nil
}

func (*managerSlot) openPaths() []string {
	return []string{"GET " + apiPrefix + "/v2/manager/version"}
}
