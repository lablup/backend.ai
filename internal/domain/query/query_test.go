package query_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/query"
)

func ptr[T any](v T) *T { return &v }

func TestPageValidate(t *testing.T) {
	cases := []struct {
		name string
		page query.Page
		want error
	}{
		{"empty", query.Page{}, nil},
		{"offset mode", query.Page{Limit: ptr(5), Offset: ptr(10)}, nil},
		{"cursor mode", query.Page{First: ptr(5), After: ptr("c")}, nil},
		{"limit with first", query.Page{Limit: ptr(5), First: ptr(5)}, query.ErrPageMixed},
		{"offset with after", query.Page{Offset: ptr(1), After: ptr("c")}, query.ErrPageMixed},
		{"limit with before", query.Page{Limit: ptr(1), Before: ptr("c")}, query.ErrPageMixed},
		{"negative limit", query.Page{Limit: ptr(-1)}, query.ErrPageNegative},
		{"negative first", query.Page{First: ptr(-1)}, query.ErrPageNegative},
		{"negative offset", query.Page{Offset: ptr(-1)}, query.ErrPageNegative},
		{"negative last", query.Page{Last: ptr(-1)}, query.ErrPageNegative},
		{"first with last", query.Page{First: ptr(1), Last: ptr(1)}, query.ErrPageDirection},
		{"zero limit", query.Page{Limit: ptr(0)}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.page.Validate(); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
}

func TestPageModeAndLimit(t *testing.T) {
	if (query.Page{}).Mode() != query.ModeOffset {
		t.Fatal("empty page must be the offset mode")
	}
	if (query.Page{After: ptr("c")}).Mode() != query.ModeCursor {
		t.Fatal("After must select the cursor mode")
	}
	cases := []struct {
		page   query.Page
		limit  int
		offset int
	}{
		{query.Page{}, query.DefaultLimit, 0},
		{query.Page{Limit: ptr(3), Offset: ptr(6)}, 3, 6},
		{query.Page{First: ptr(7)}, 7, 0},
		{query.Page{Last: ptr(8)}, 8, 0},
		{query.Page{After: ptr("c")}, query.DefaultLimit, 0},
	}
	for _, c := range cases {
		if got := c.page.EffectiveLimit(); got != c.limit {
			t.Errorf("%+v limit = %d, want %d", c.page, got, c.limit)
		}
		if got := c.page.EffectiveOffset(); got != c.offset {
			t.Errorf("%+v offset = %d, want %d", c.page, got, c.offset)
		}
	}
	if query.DefaultLimit != 10 {
		t.Fatalf("DefaultLimit = %d", query.DefaultLimit)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	id := uuid.MustParse("7a3f5b1e-0c2d-4e8a-9b6f-1d2c3e4f5a6b")
	cursor := query.EncodeCursor(id)
	raw, err := base64.StdEncoding.DecodeString(cursor)
	if err != nil || string(raw) != "cursor:v1:"+id.String() {
		t.Fatalf("cursor = %q (%v)", raw, err)
	}
	got, err := query.DecodeCursor(cursor)
	if err != nil || got != id {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestDecodeCursorInvalid(t *testing.T) {
	cases := map[string]string{
		"not base64":   "!!!",
		"wrong prefix": base64.StdEncoding.EncodeToString([]byte("cursor:v2:" + uuid.Must(uuid.NewV7()).String())),
		"not a uuid":   base64.StdEncoding.EncodeToString([]byte("cursor:v1:abc")),
	}
	for name, cursor := range cases {
		if _, err := query.DecodeCursor(cursor); !errors.Is(err, query.ErrCursorInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestFilterJSON(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	var u query.UUIDFilter
	if err := json.Unmarshal([]byte(`{"in":["`+id.String()+`"],"not_equals":"`+id.String()+`"}`), &u); err != nil {
		t.Fatal(err)
	}
	if len(u.In) != 1 || u.In[0] != id || u.NotEquals == nil || *u.NotEquals != id || u.Equals != nil {
		t.Fatalf("uuid filter = %+v", u)
	}

	var s query.StringFilter
	if err := json.Unmarshal([]byte(`{"i_contains":"Ab","not_starts_with":"x"}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.IContains == nil || *s.IContains != "Ab" || s.NotStartsWith == nil || *s.NotStartsWith != "x" || s.Equals != nil {
		t.Fatalf("string filter = %+v", s)
	}

	var tf query.TimeFilter
	if err := json.Unmarshal([]byte(`{"after":"2026-01-02T03:04:05Z"}`), &tf); err != nil {
		t.Fatal(err)
	}
	if tf.After == nil || !tf.After.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) || tf.Before != nil {
		t.Fatalf("time filter = %+v", tf)
	}
}

func TestOrderAndResult(t *testing.T) {
	type field string
	o := query.Order[field]{Field: "name", Direction: query.Desc}
	if o.Direction == query.Asc {
		t.Fatal("direction")
	}
	r := query.Result[int]{Items: []int{1}, Total: 1}
	if len(r.Items) != 1 || r.HasNext {
		t.Fatalf("result = %+v", r)
	}
}
