package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	notificationchannelsrest "github.com/lablup/backend.ai/internal/api/rest/notificationchannels"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	notificationservice "github.com/lablup/backend.ai/internal/service/notification"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	notificationchannelstore "github.com/lablup/backend.ai/internal/store/api/notificationchannel"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// notificationChannelSlot is the slot of the NotificationChannel (REST tag
// notificationchannels): the store, the REST tag and the Ops of the resolver. It builds the
// service of the test messages of the channels and the rules, and gives it to the slot of the
// rules.
type notificationChannelSlot struct {
	emptySlot
	store  *notificationchannelstore.Store
	tester *notificationservice.Service
}

func (s *notificationChannelSlot) build(d storeDeps) error {
	reg, err := notificationChannelRegistry(d.registries)
	if err != nil {
		return err
	}
	st, err := notificationchannelstore.New(notificationchannelstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
		Registry:  reg,
		Secrets:   d.secrets,
		Switcher:  d.entityExt,
	})
	if err != nil {
		return err
	}
	rules, err := slotOf[*notificationRuleSlot](d)
	if err != nil {
		return err
	}
	tester, err := notificationservice.New(notificationservice.Deps{
		Channels: st,
		Rules:    rules.store,
		Sender:   notificationservice.NewRouter(notificationservice.NewWebhook(nil).StatusOnly(), notificationservice.NewEmail(notificationservice.EmailOptions{})),
	}, notificationservice.Options{})
	if err != nil {
		return err
	}
	s.store = st
	s.tester = tester
	rules.tester = tester
	return nil
}

func (s *notificationChannelSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	notificationchannelsrest.Mount(mux, baseURL, notificationchannelsrest.Deps{Ops: s.store, Tester: s.tester}, v)
}

func (s *notificationChannelSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the notification channel store is not built")
	}
	if s.tester == nil {
		return errors.New("the notification test service is not built")
	}
	r.UseNotificationChannels(s.store)
	r.UseNotificationChannelTester(s.tester)
	return nil
}

// notificationChannelRegistry returns the registry of the channel types from the list the slots
// read in storeDeps.registries.
func notificationChannelRegistry(list []entityext.Switchable) (*notificationchannel.Registry, error) {
	for _, s := range list {
		if reg, ok := s.(*notificationchannel.Registry); ok {
			return reg, nil
		}
	}
	return nil, errors.New("the notification channel registry is not registered")
}
