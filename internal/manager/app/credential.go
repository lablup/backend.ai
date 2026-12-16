package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	credentialsrest "github.com/lablup/backend.ai/internal/api/rest/credentials"
	"github.com/lablup/backend.ai/internal/api/validate"
	credentialservice "github.com/lablup/backend.ai/internal/service/credential"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	credentialstore "github.com/lablup/backend.ai/internal/store/api/credential"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// credentialSlot is the slot of the Credential (REST tag credentials).
type credentialSlot struct {
	emptySlot
	store *credentialstore.Store
	check *credentialservice.Service
}

func (s *credentialSlot) build(d storeDeps) error {
	store, err := credentialstore.New(credentialstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: d.positions,
		Secrets:   d.secrets,
		Wakeup:    d.wake,
	})
	if err != nil {
		return err
	}
	check, err := credentialservice.New(credentialservice.Deps{Store: store, Registry: d.registry})
	if err != nil {
		return err
	}
	s.store = store
	s.check = check
	return nil
}

func (s *credentialSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	credentialsrest.Mount(mux, baseURL, credentialsrest.Ops{Credentials: s.store, Check: s.check}, v)
}

func (s *credentialSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the credential store is not built")
	}
	r.UseCredentials(s.store)
	r.UseCredentialCheck(s.check)
	return nil
}
