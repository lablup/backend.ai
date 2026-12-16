package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	sshkeysrest "github.com/lablup/backend.ai/internal/api/rest/sshkeys"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sshkeystore "github.com/lablup/backend.ai/internal/store/api/sshkey"
)

// sshKeySlot is the slot of the SSHKey (REST tag ssh-keys).
type sshKeySlot struct {
	emptySlot
	store *sshkeystore.Store
}

func (s *sshKeySlot) build(d storeDeps) error {
	store, err := sshkeystore.New(sshkeystore.Deps{Pools: d.pools, Gate: d.gate, Audit: audit.New(), Positions: d.positions})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *sshKeySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	sshkeysrest.Mount(mux, baseURL, s.store, v)
}

func (s *sshKeySlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the ssh key store is not built")
	}
	r.UseSSHKeys(s.store)
	return nil
}
