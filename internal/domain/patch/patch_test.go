package patch_test

import (
	"encoding/json"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/patch"
)

type update struct {
	Name  patch.Value[string] `json:"name,omitzero"`
	Quota patch.Value[int]    `json:"quota,omitzero"`
}

func TestStates(t *testing.T) {
	var zero patch.Value[string]
	if !zero.IsOmitted() || zero.IsSet() || zero.IsNull() {
		t.Fatal("zero value is not omitted")
	}
	s := patch.Set("a")
	if v, ok := s.Get(); !ok || v != "a" || !s.IsSet() || s.IsOmitted() || s.IsNull() {
		t.Fatal("set state wrong")
	}
	n := patch.Null[string]()
	if _, ok := n.Get(); ok || !n.IsNull() || n.IsSet() || n.IsOmitted() {
		t.Fatal("null state wrong")
	}
	o := patch.Omit[string]()
	if _, ok := o.Get(); ok || !o.IsOmitted() {
		t.Fatal("omit state wrong")
	}
}

func TestSetZeroValueIsNotOmitted(t *testing.T) {
	v := patch.Set(0)
	if got, ok := v.Get(); !ok || got != 0 || v.IsOmitted() {
		t.Fatal("setting the zero value must stay set")
	}
}

func TestUnmarshalThreeStates(t *testing.T) {
	var u update
	if err := json.Unmarshal([]byte(`{"name":"x","quota":null}`), &u); err != nil {
		t.Fatal(err)
	}
	if v, ok := u.Name.Get(); !ok || v != "x" {
		t.Fatalf("name = %+v", u.Name)
	}
	if !u.Quota.IsNull() {
		t.Fatalf("quota = %+v", u.Quota)
	}

	var empty update
	if err := json.Unmarshal([]byte(`{}`), &empty); err != nil {
		t.Fatal(err)
	}
	if !empty.Name.IsOmitted() || !empty.Quota.IsOmitted() {
		t.Fatal("absent keys must stay omitted")
	}
}

func TestUnmarshalWrongType(t *testing.T) {
	var u update
	if err := json.Unmarshal([]byte(`{"quota":"many"}`), &u); err == nil {
		t.Fatal("expected a type error")
	}
}

func TestMarshal(t *testing.T) {
	raw, err := json.Marshal(update{Name: patch.Set("x"), Quota: patch.Null[int]()})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"name":"x","quota":null}` {
		t.Fatalf("json = %s", raw)
	}
	raw, err = json.Marshal(update{})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{}` {
		t.Fatalf("omitted fields were encoded: %s", raw)
	}
}
