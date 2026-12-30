package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// language is a language of a figure.
type language string

const (
	english language = "en"
	korean  language = "ko"
)

// text is one text of a figure in both languages.
type text struct {
	EN string `yaml:"en"`
	KO string `yaml:"ko"`
}

func (t text) in(l language) string {
	if l == korean {
		return t.KO
	}
	return t.EN
}

// The states of a box and of a step.
const (
	stateExists  = "exists"
	statePartial = "partial"
	statePlanned = "planned"
)

// The kinds of a box besides an entity, which has none.
const (
	// kindField: a row that belongs to one entity. The entity decides who may read and change it.
	kindField = "field"
	// kindDangling: a field whose table holds the fields of several entity types, such as a label.
	// The entity a row records decides who may read and change it.
	kindDangling = "dangling"
	// kindRelation: a row that joins two entities.
	kindRelation = "relation"
)

// every is the type of a field that any entity can have.
const every = "*"

// The groups of the entities. A type is in one group in every figure.
const (
	groupWork         = "work"
	groupOrganization = "organization"
	groupCatalog      = "catalog"
	groupResource     = "resource"
	// groupCredential: what the service uses to connect to a system outside.
	groupCredential = "credential"
	// groupLink: what joins an organization to a resource, such as an access. Nothing depends on it.
	groupLink = "link"
	// groupRecord: the records and the settings. Any group may be recorded, and none depends on one.
	groupRecord = "record"
)

// groupUses returns the groups the group may depend on besides itself, and false for an unknown one.
func groupUses(group string) ([]string, bool) {
	switch group {
	case groupWork:
		return []string{groupOrganization, groupCatalog, groupResource}, true
	case groupCatalog:
		return []string{groupOrganization, groupResource}, true
	case groupResource:
		return []string{groupCredential}, true
	case groupOrganization, groupCredential:
		return nil, true
	case groupLink:
		return []string{groupOrganization, groupCatalog, groupResource}, true
	case groupRecord:
		return []string{groupWork, groupOrganization, groupCatalog, groupResource, groupCredential}, true
	default:
		return nil, false
	}
}

// exception is a field of the API that depends on a group its type may not depend on.
type exception struct {
	Type  string `yaml:"type"`
	Field string `yaml:"field"`
	Why   text   `yaml:"why"`
}

// figure is one data file. It has one of panels, steps and a sketch.
type figure struct {
	Title  text    `yaml:"title"`
	Panels []panel `yaml:"panels"`
	// Start is where a user comes in, above the panels.
	Start start `yaml:"start"`
	// Frames join panels side by side that depend on the same lower panels, with one line for all.
	Frames [][]string `yaml:"frames"`
	// Exceptions are the known fields that break the rule of the groups.
	Exceptions []exception `yaml:"exceptions"`
	Lanes      []lane      `yaml:"lanes"`
	// Enum is the GraphQL enum the Result of a step is a value of.
	Enum  string `yaml:"enum"`
	Steps []step `yaml:"steps"`
	// Sketch is a figure of an idea, with the place of each part (sketch.go).
	Sketch *sketch `yaml:"sketch"`
}

// start is the user at the top of a figure and the panels the user works with.
type start struct {
	Label text        `yaml:"label"`
	To    []startLine `yaml:"to"`
}

type startLine struct {
	Panel string `yaml:"panel"`
	Label text   `yaml:"label"`
}

// panel is a group of boxes that depend on each other. What depends on more stands higher: a line
// goes down, or to the panel right beside it, and never up.
type panel struct {
	ID string `yaml:"id"`
	// Group is the group of the boxes.
	Group string `yaml:"group"`
	Label text   `yaml:"label"`
	Note  text   `yaml:"note"`
	// Col and Row are the first column and row, from 1. Span and Rows are how many it takes, 1
	// when they are 0.
	Col  int `yaml:"col"`
	Row  int `yaml:"row"`
	Span int `yaml:"span"`
	Rows int `yaml:"rows"`
	// Across is the number of boxes side by side, 1 when it is 0.
	Across int `yaml:"across"`
	// Uses are the panels below or beside it that the boxes may refer to, with a line where the way down is free.
	Uses  []string `yaml:"uses"`
	Boxes []box    `yaml:"boxes"`
}

func (p panel) endCol() int { return p.Col + max(p.Span, 1) - 1 }
func (p panel) endRow() int { return p.Row + max(p.Rows, 1) - 1 }

// beside is true when the two panels touch in one row.
func (p panel) beside(o panel) bool {
	return p.Row <= o.endRow() && o.Row <= p.endRow() && (p.endCol()+1 == o.Col || o.endCol()+1 == p.Col)
}

func (p panel) across() int { return max(p.Across, 1) }

// box is one entity of a panel.
type box struct {
	ID string `yaml:"id"`
	// Type is the GraphQL type. A planned box names the type it will get, when that is settled.
	Type  string `yaml:"type"`
	Label text   `yaml:"label"`
	Note  text   `yaml:"note"`
	State string `yaml:"state"`
	// Kind is empty for an entity.
	Kind string `yaml:"kind"`
	// Owner is the box above it in the panel that a field or a relation belongs to. It is drawn set in.
	Owner string `yaml:"owner"`
	// Of are the GraphQL types a field belongs to when it is drawn away from them. The boxes of
	// these types name the field in every figure.
	Of []string `yaml:"of"`
	// In is the box of the panel that contains this one, such as the domain of a project. The
	// contained boxes follow it, and the panel has one box across.
	In string `yaml:"in"`
	// Owns are the boxes that each entity of this one can have of its own, such as a role. They are
	// drawn as small marks.
	Owns []string `yaml:"owns"`
	// With are the other GraphQL types the box stands for, such as a relation.
	With []string `yaml:"with"`
	// External is true for a resource that exists outside and is only registered. The external
	// boxes come last in a panel.
	External bool `yaml:"external"`
	// Makes is what the entity makes outside. Deleting the entity deletes it too.
	Makes text  `yaml:"makes"`
	Refs  []ref `yaml:"refs"`
	// Tables are the tables of the entity, when they are not the one of each of its types.
	// An empty list says that the database has none. The drawing does not read it.
	Tables []string `yaml:"tables"`
}

// ref is a relation the type holds: its Field points to the box To. A planned box has no Field.
type ref struct {
	Field string `yaml:"field"`
	To    string `yaml:"to"`
	// Member is true when To groups or holds the box, so that To is the one that depends on it.
	Member bool `yaml:"member"`
	// Label is the text beside the line to the next box.
	Label text `yaml:"label"`
}

// lane is who does the steps of a flow figure.
type lane struct {
	ID    string `yaml:"id"`
	Label text   `yaml:"label"`
}

// step is one step of a flow figure. The steps are in order.
type step struct {
	ID    string `yaml:"id"`
	Lane  string `yaml:"lane"`
	Label text   `yaml:"label"`
	Note  text   `yaml:"note"`
	State string `yaml:"state"`
	// Operation is the GraphQL mutation of the step.
	Operation string `yaml:"operation"`
	// Result is the value of Enum the entity has after the step.
	Result string `yaml:"result"`
}

func loadFigure(path string) (*figure, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var f figure
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return &f, nil
}

// belonging is a field as the box of its entity names it.
type belonging struct {
	id    string
	kind  string
	state string
	label text
}

// belongings are the fields of each GraphQL type in all the figures, the dangling ones last.
func belongings(figures []*figure) map[string][]belonging {
	out := make(map[string][]belonging)
	for _, f := range figures {
		for _, p := range f.Panels {
			for _, b := range p.Boxes {
				if b.Kind != kindField && b.Kind != kindDangling {
					continue
				}
				of := b.Of
				if i := slices.IndexFunc(p.Boxes, func(o box) bool { return o.ID == b.Owner }); i >= 0 {
					of = []string{p.Boxes[i].Type}
				}
				for _, t := range of {
					if t != "" && t != every && !slices.ContainsFunc(out[t], func(o belonging) bool { return o.id == b.ID }) {
						out[t] = append(out[t], belonging{id: b.ID, kind: b.Kind, state: b.State, label: b.Label})
					}
				}
			}
		}
	}
	for _, list := range out {
		slices.SortStableFunc(list, func(a, b belonging) int { return strings.Compare(b.kind, a.kind) })
	}
	return out
}
