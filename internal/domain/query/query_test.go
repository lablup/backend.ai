package query_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestPageValidate(t *testing.T) {
	cases := []struct {
		name string
		page query.Page
		want error
	}{
		{"empty", query.Page{}, nil},
		{"limit and offset", query.Page{Limit: new(5), Offset: new(10)}, nil},
		{"zero limit", query.Page{Limit: new(0)}, nil},
		{"negative limit", query.Page{Limit: new(-1)}, query.ErrPageNegative},
		{"negative offset", query.Page{Offset: new(-1)}, query.ErrPageNegative},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.page.Validate(); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
}

func TestPageEffective(t *testing.T) {
	cases := []struct {
		page   query.Page
		limit  int
		offset int
	}{
		{query.Page{}, query.DefaultLimit, 0},
		{query.Page{Limit: new(3), Offset: new(6)}, 3, 6},
		{query.Page{Offset: new(4)}, query.DefaultLimit, 4},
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

func TestDecimalValid(t *testing.T) {
	for v, want := range map[string]bool{
		"0": true, "12": true, "-3": true, "0.50": true, "-0.5": true,
		"": false, "-": false, "1.": false, ".5": false, "1e5": false, "+1": false, "1.2.3": false, "a": false, "--1": false,
	} {
		if got := query.Decimal(v).Valid(); got != want {
			t.Errorf("Valid(%q) = %v, want %v", v, got, want)
		}
	}
}
