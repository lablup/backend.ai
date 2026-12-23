package metricchart_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricchart"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

type checker struct{ err error }

func (c checker) CheckQuery(string) error { return c.err }

func valid() metricchart.CreateInput {
	return metricchart.CreateInput{
		TargetType: metricchart.TargetAgent, Source: metricchart.SourceAgentMetric, Name: "n", Query: "up",
	}
}

func TestCreateInputRules(t *testing.T) {
	empty, long := "", strings.Repeat("u", metricchart.MaxUnitLength+1)
	negative := -1
	for name, change := range map[string]func(*metricchart.CreateInput){
		"target type": func(in *metricchart.CreateInput) { in.TargetType = "global" },
		"source":      func(in *metricchart.CreateInput) { in.Source = "log" },
		"node metrics of a session": func(in *metricchart.CreateInput) {
			in.TargetType = metricchart.TargetSession
		},
		"blank name": func(in *metricchart.CreateInput) { in.Name = "  " },
		"long name":  func(in *metricchart.CreateInput) { in.Name = strings.Repeat("n", metricchart.MaxNameLength+1) },
		"long query": func(in *metricchart.CreateInput) { in.Query = strings.Repeat("q", metricchart.MaxQueryLength+1) },
		"empty unit": func(in *metricchart.CreateInput) { in.Unit = &empty },
		"long unit":  func(in *metricchart.CreateInput) { in.Unit = &long },
		"rank":       func(in *metricchart.CreateInput) { in.Rank = &negative },
	} {
		in := valid()
		change(&in)
		_, err := in.Chart(checker{})
		if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
			t.Errorf("%s: %v, want InvalidInput", name, err)
		}
	}
	if _, err := valid().Chart(checker{}); err != nil {
		t.Fatal(err)
	}
	_, err := valid().Chart(checker{err: errors.New("parse error")})
	if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
		t.Fatalf("a query the checker rejects: %v, want InvalidInput", err)
	}
}

func TestUpdateInputRules(t *testing.T) {
	for name, in := range map[string]metricchart.UpdateInput{
		"nothing":   {},
		"null name": {Name: patch.Null[string]()},
		"null rank": {Rank: patch.Null[int]()},
		"rank":      {Rank: patch.Set(-1)},
	} {
		if kind, _ := errcode.KindOf(in.Validate(checker{})); kind != errcode.InvalidInput {
			t.Errorf("%s: want InvalidInput", name)
		}
	}
}

func TestATargetIDDoesNotMoveToAnotherKind(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	cur := metricchart.Chart{TargetType: metricchart.TargetAgent, TargetID: &id, Source: metricchart.SourceSessionMetric, Name: "n", Query: "up"}
	move := patch.Set(metricchart.TargetResourceGroup)

	_, err := metricchart.UpdateInput{TargetType: move}.Apply(cur)
	if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
		t.Fatalf("a new target type without a target id: %v, want InvalidInput", err)
	}
	for name, in := range map[string]metricchart.UpdateInput{
		"new id":    {TargetType: move, TargetID: patch.Set(uuid.Must(uuid.NewV7()))},
		"null id":   {TargetType: move, TargetID: patch.Null[uuid.UUID]()},
		"same type": {TargetType: patch.Set(metricchart.TargetAgent)},
	} {
		if _, err := in.Apply(cur); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
