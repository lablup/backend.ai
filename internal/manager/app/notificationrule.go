package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	notificationrulesrest "github.com/lablup/backend.ai/internal/api/rest/notificationrules"
	"github.com/lablup/backend.ai/internal/api/validate"
	notificationservice "github.com/lablup/backend.ai/internal/service/notification"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	notificationrulestore "github.com/lablup/backend.ai/internal/store/api/notificationrule"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// notificationRuleSlot is the slot of the NotificationRule (REST tag notificationrules): the
// store, the REST tag and the Ops of the resolver. The service of the test messages is built by
// the slot of the channels, which sets tester at its build.
type notificationRuleSlot struct {
	emptySlot
	store  *notificationrulestore.Store
	tester *notificationservice.Service
}

func (s *notificationRuleSlot) build(d storeDeps) error {
	st, err := notificationrulestore.New(notificationrulestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = st
	return nil
}

func (s *notificationRuleSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	notificationrulesrest.Mount(mux, baseURL, notificationrulesrest.Deps{Ops: s.store, Tester: s.tester}, v)
}

func (s *notificationRuleSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the notification rule store is not built")
	}
	if s.tester == nil {
		return errors.New("the notification test service is not built")
	}
	r.UseNotificationRules(s.store)
	r.UseNotificationRuleTester(s.tester)
	return nil
}
