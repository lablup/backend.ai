package metricchart_test

import (
	"errors"
	"strings"
	"testing"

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
