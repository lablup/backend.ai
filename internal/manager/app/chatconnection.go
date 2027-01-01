package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	chatconnectionsrest "github.com/lablup/backend.ai/internal/api/rest/chatconnections"
	"github.com/lablup/backend.ai/internal/api/validate"
	chatconnectionstore "github.com/lablup/backend.ai/internal/store/api/chatconnection"
)

// chatConnectionSlot is the slot of the ChatConnection (REST tag chat-connections).
type chatConnectionSlot struct {
	emptySlot
	store *chatconnectionstore.Store
}

func (s *chatConnectionSlot) build(d storeDeps) error {
	store, err := chatconnectionstore.New(chatconnectionstore.Deps{Pipeline: d.env, Secrets: d.secrets})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *chatConnectionSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	chatconnectionsrest.Mount(mux, baseURL, s.store, v)
}

func (s *chatConnectionSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the chat connection store is not built")
	}
	r.UseChatConnections(s.store)
	return nil
}
