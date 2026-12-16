package resolver

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/loginhistory"
	"github.com/lablup/backend.ai/internal/domain/loginsession"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestLoginSessionNodeHasTheRelayIDAndTheUpperCaseStatus(t *testing.T) {
	id, user := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	s := loginsession.LoginSession{
		ID: entity.NewFieldID[entity.LoginSessionKind](id), UserID: entity.NewID[entity.UserKind](user),
		Status: loginsession.StatusRevoked, CreatedAt: time.Unix(1, 0),
	}
	n := loginSessionNode(s)
	if n.FieldID != id || n.UserID != user || n.Status != gen.LoginSessionStatusRevoked || n.LoginClientTypeID != nil {
		t.Fatalf("node = %+v", n)
	}
	if n.ID != compat.EncodeRelayID(loginSessionTypeName, id) {
		t.Fatalf("id = %q, want the Relay id of the session", n.ID)
	}
}

func TestLoginSessionFilterLowersTheStatusAndKeepsTheNesting(t *testing.T) {
	active := gen.LoginSessionStatusActive
	f := loginSessionScopedFilter(gen.ScopedLoginSessionFilter{
		Status: &gen.LoginSessionStatusEnumFilter{Equals: &active},
		Or:     []*gen.ScopedLoginSessionFilter{{Status: &gen.LoginSessionStatusEnumFilter{In: []gen.LoginSessionStatus{gen.LoginSessionStatusRevoked}}}},
	})
	if f.Status == nil || f.Status.Equals == nil || *f.Status.Equals != loginsession.StatusActive {
		t.Fatalf("status = %+v, want active", f.Status)
	}
	if len(f.Or) != 1 || f.Or[0].Status == nil || f.Or[0].Status.In[0] != loginsession.StatusRevoked {
		t.Fatalf("nested = %+v", f.Or)
	}
}

func TestLoginSessionOrdersKeepTheDirection(t *testing.T) {
	desc := gen.OrderDirectionDesc
	got := loginSessionOrders([]*gen.LoginSessionOrderBy{{CreatedAt: &desc}})
	if len(got) != 1 || got[0] != (query.Order[loginsession.OrderField]{Field: loginsession.OrderCreatedAt, Direction: query.Desc}) {
		t.Fatalf("orders = %+v", got)
	}
}

func TestLoginHistoryNodeHasTheDomainAndTheUpperCaseResult(t *testing.T) {
	id, domain := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	d := entity.NewID[entity.DomainKind](domain)
	n := loginHistoryNode(loginhistory.LoginHistory{
		ID: entity.NewFieldID[entity.LoginHistoryKind](id), DomainID: &d, Result: loginhistory.ResultFailedBlocked,
	})
	if n.FieldID != id || n.DomainID == nil || *n.DomainID != domain || n.Result != gen.LoginAttemptResultFailedBlocked {
		t.Fatalf("node = %+v", n)
	}
}

func TestLoginHistoryGroupsKeepTheTimeZone(t *testing.T) {
	got, err := loginHistoryGroups(&gen.LoginHistoryGroupBy{
		Result:    &gen.EnumGroup{},
		CreatedAt: &gen.DateTimeGroup{Interval: gen.AggregateIntervalWeek, Timezone: "UTC"},
	})
	if err != nil || len(got) != 2 || got[1].Field != loginhistory.GroupCreatedAt || got[1].Interval == nil || *got[1].Interval != query.Week {
		t.Fatalf("groups = %+v, %v", got, err)
	}
}
