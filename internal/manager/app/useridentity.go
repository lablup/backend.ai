package app

import (
	"errors"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	useridentitystore "github.com/lablup/backend.ai/internal/store/api/useridentity"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// userIdentitySlot is the slot of the external identities of the users (BEP-1101). It has no
// REST tag and no GraphQL Ops: the login routes read its store (useridentity.Resolver) with
// slotOf[*userIdentitySlot].
type userIdentitySlot struct {
	emptySlot
	store *useridentitystore.Store
}

func (s *userIdentitySlot) build(d storeDeps) error {
	users, err := slotOf[*userSlot](d)
	if err != nil {
		return err
	}
	refresh, err := secretcol.NewRowBound(d.secrets, schema.UserIdentitiesRefreshToken)
	if err != nil {
		return err
	}
	st, err := useridentitystore.New(useridentitystore.Deps{
		Pools:        d.pools,
		Audit:        audit.New(),
		Positions:    d.positions,
		Graph:        graph.New(),
		Users:        users.store,
		RefreshToken: refresh,
	})
	if err != nil {
		return err
	}
	s.store = st
	return nil
}

func (s *userIdentitySlot) connect(*resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the user identity store is not built")
	}
	return nil
}
