package auditlog_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestTargetNamesOneThing(t *testing.T) {
	e := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	u := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	cases := map[string]struct {
		scopes []auditlog.Target
		ok     bool
	}{
		"entity":  {[]auditlog.Target{{Entity: &e}}, true},
		"user":    {[]auditlog.Target{{User: &u}}, true},
		"none":    {nil, false},
		"two":     {[]auditlog.Target{{Entity: &e}, {User: &u}}, false},
		"both":    {[]auditlog.Target{{Entity: &e, User: &u}}, false},
		"empty":   {[]auditlog.Target{{}}, false},
		"untyped": {[]auditlog.Target{{Entity: &entity.RuntimeID{UUID: e.UUID}}}, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := auditlog.ScopedTarget(c.scopes)
			if (err == nil) != c.ok {
				t.Fatalf("err = %v, want ok = %v", err, c.ok)
			}
		})
	}
}

func TestTargetRuntime(t *testing.T) {
	u := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	if got := (auditlog.Target{User: &u}).Runtime(); got != u.Runtime() {
		t.Fatalf("runtime = %v, want %v", got, u.Runtime())
	}
}

func TestAggregateNeedsCreatedAt(t *testing.T) {
	at := time.Now()
	cases := map[string]struct {
		in auditlog.AggregateInput
		ok bool
	}{
		"no time": {auditlog.AggregateInput{}, false},
		"empty":   {auditlog.AggregateInput{Filter: auditlog.Filter{CreatedAt: &query.TimeFilter{}}}, false},
		"after":   {auditlog.AggregateInput{Filter: auditlog.Filter{CreatedAt: &query.TimeFilter{After: &at}}}, true},
		"duplicate": {auditlog.AggregateInput{
			Filter:  auditlog.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			GroupBy: []auditlog.Group{{Field: auditlog.GroupStatus}, {Field: auditlog.GroupStatus}},
		}, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if err := c.in.Validate(); (err == nil) != c.ok {
				t.Fatalf("err = %v, want ok = %v", err, c.ok)
			}
		})
	}
}
