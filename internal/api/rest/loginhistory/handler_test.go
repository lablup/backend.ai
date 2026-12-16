package loginhistoryrest

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/loginhistoryapi"
	"github.com/lablup/backend.ai/internal/api/rest/loginhistory/gen"
	"github.com/lablup/backend.ai/internal/domain/loginhistory"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type captureOps struct {
	loginhistoryapi.Ops
	cursor    loginhistory.CursorSearchInput
	aggregate loginhistory.AggregateInput
	scoped    loginhistory.ScopedSearchInput
}

func (c *captureOps) GlobalCursorSearch(_ context.Context, in loginhistory.CursorSearchInput) (loginhistory.CursorPage, error) {
	c.cursor = in
	return loginhistory.CursorPage{Items: []loginhistory.Item{{Cursor: "c1"}, {Cursor: "c2"}}, HasNext: true}, nil
}

func (c *captureOps) GlobalAggregate(_ context.Context, in loginhistory.AggregateInput) (query.AggregateResult, error) {
	c.aggregate = in
	res := "success"
	return query.AggregateResult{
		Total:  query.AggregateValues{Count: 3},
		Groups: []query.AggregateGroup{{Keys: []query.GroupKey{{Text: &res}, {}}, Values: query.AggregateValues{Count: 3}}},
	}, nil
}

func (c *captureOps) ScopedSearch(_ context.Context, in loginhistory.ScopedSearchInput) (query.Result[loginhistory.LoginHistory], error) {
	c.scoped = in
	return query.Result[loginhistory.LoginHistory]{}, nil
}

func TestCursorSearchKeepsTheCursorAndAnswersThePageInfo(t *testing.T) {
	ops := &captureOps{}
	after, limit := "c0", 2
	res, err := (&Handler{ops: ops}).AdminSearchLoginHistoriesCursor(t.Context(), gen.AdminSearchLoginHistoriesCursorRequestObject{
		Body: &gen.AdminSearchLoginHistoriesCursorInput{After: &after, Limit: &limit},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ops.cursor.After == nil || *ops.cursor.After != "c0" || ops.cursor.Limit == nil || *ops.cursor.Limit != 2 {
		t.Fatalf("cursor input = %+v", ops.cursor)
	}
	got := res.(gen.AdminSearchLoginHistoriesCursor200JSONResponse)
	if len(got.Edges) != 2 || !got.PageInfo.HasNextPage || got.PageInfo.EndCursor == nil || *got.PageInfo.EndCursor != "c2" {
		t.Fatalf("connection = %+v", got)
	}
}

func TestAggregateKeepsTheGroupsAndTheTimeZone(t *testing.T) {
	ops := &captureOps{}
	res, err := (&Handler{ops: ops}).AdminAggregateLoginHistories(t.Context(), gen.AdminAggregateLoginHistoriesRequestObject{
		Body: &gen.AdminAggregateLoginHistoriesInput{GroupBy: &gen.LoginHistoryGroupBy{
			Result:    &gen.EnumGroup{},
			CreatedAt: &gen.DateTimeGroup{Interval: gen.Day, Timezone: "Asia/Seoul"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := ops.aggregate.GroupBy
	if len(g) != 2 || g[0].Field != loginhistory.GroupResult || g[1].Field != loginhistory.GroupCreatedAt || g[1].Timezone == nil || *g[1].Timezone != "Asia/Seoul" {
		t.Fatalf("groups = %+v", g)
	}
	if got := res.(gen.AdminAggregateLoginHistories200JSONResponse); got.Total.Count != 3 || len(got.Groups) != 1 {
		t.Fatalf("aggregate = %+v", got)
	}
}

func TestAggregateRejectsIncludeEmpty(t *testing.T) {
	yes := true
	_, err := (&Handler{ops: &captureOps{}}).AdminAggregateLoginHistories(t.Context(), gen.AdminAggregateLoginHistoriesRequestObject{
		Body: &gen.AdminAggregateLoginHistoriesInput{GroupBy: &gen.LoginHistoryGroupBy{Result: &gen.EnumGroup{IncludeEmpty: &yes}}},
	})
	if err == nil {
		t.Fatal("want an error for includeEmpty")
	}
}

func TestScopedSearchKeepsTheUsers(t *testing.T) {
	ops := &captureOps{}
	user := uuid.Must(uuid.NewV7())
	_, err := (&Handler{ops: ops}).ScopedSearchLoginHistories(t.Context(), gen.ScopedSearchLoginHistoriesRequestObject{
		Body: &gen.ScopedSearchLoginHistoriesInput{Scope: gen.LoginHistoryScope{UserIds: []uuid.UUID{user}}},
	})
	if err != nil || len(ops.scoped.UserIDs) != 1 || ops.scoped.UserIDs[0].UUID() != user {
		t.Fatalf("ScopedSearch got %+v, %v", ops.scoped, err)
	}
}
