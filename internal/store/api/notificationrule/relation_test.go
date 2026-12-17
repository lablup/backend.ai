package notificationrulestore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// namedChannel makes a webhook channel with the name.
func (e env) namedChannel(t *testing.T, name string) entity.NotificationChannelID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(t, `INSERT INTO notification_channels (id, name, type, settings, enabled) VALUES ($1, $2, 'webhook', '{"url":"http://example.com"}', true)`, id, name)
	cid := entity.NewID[entity.NotificationChannelKind](id)
	provision(t, e.pool, e.global, cid.Runtime())
	return cid
}

func (e env) ruleNames(t *testing.T, f notificationrule.Filter) []string {
	t.Helper()
	res, err := e.store.GlobalSearch(e.admin, notificationrule.SearchInput{Filter: f})
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(res.Items))
	for i, v := range res.Items {
		names[i] = v.Name
	}
	return names
}

func TestSearchByTheChannelOfTheRule(t *testing.T) {
	e := newEnv(t)
	ops, dev := e.namedChannel(t, "ops"), e.namedChannel(t, "dev")
	e.rule(t, ops, "a")
	e.rule(t, dev, "b")
	byName := func(name string) *notificationrule.ChannelFilter {
		return &notificationrule.ChannelFilter{Name: &query.StringFilter{Equals: &name}}
	}
	for label, c := range map[string]struct {
		rel  query.Relation[notificationrule.ChannelFilter]
		want string
	}{
		"some":  {query.Relation[notificationrule.ChannelFilter]{Some: byName("ops")}, "a"},
		"every": {query.Relation[notificationrule.ChannelFilter]{Every: byName("ops")}, "a"},
		"none":  {query.Relation[notificationrule.ChannelFilter]{None: byName("ops")}, "b"},
	} {
		got := e.ruleNames(t, notificationrule.Filter{Channel: &c.rel})
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: rules = %v, want only %s", label, got, c.want)
		}
	}
	exists := true
	if got := e.ruleNames(t, notificationrule.Filter{Channel: &query.Relation[notificationrule.ChannelFilter]{Exists: &exists}}); len(got) != 2 {
		t.Errorf("exists: rules = %v, want both", got)
	}
}
