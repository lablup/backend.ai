package main

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func testSchema() schema {
	return schema{
		"Session":      {"project": true},
		"Project":      {},
		"Part":         {"fieldId": true},
		"Mutation":     {"createSession": true},
		"SessionState": {"RUNNING": true},
	}
}

// testPanels has a panel that joins two others standing side by side.
func testPanels() *figure {
	name := text{EN: "a & b", KO: "가"}
	return &figure{Title: name, Panels: []panel{
		{ID: "top", Group: groupWork, Label: name, Col: 1, Row: 1, Span: 2, Uses: []string{"left", "right"}, Boxes: []box{
			{ID: "session", Type: "Session", Label: name, State: stateExists, Refs: []ref{{Field: "project", To: "project"}}},
		}},
		{ID: "left", Group: groupOrganization, Label: name, Col: 1, Row: 2, Boxes: []box{
			{ID: "project", Type: "Project", Label: name, State: stateExists},
			{ID: "middle", Label: name, State: stateExists},
			{ID: "last", Type: "Session", Label: name, State: stateExists, Refs: []ref{{Field: "project", To: "middle", Member: true}, {Field: "project", To: "project", Member: true}}},
		}},
		{ID: "right", Group: groupResource, Label: name, Col: 2, Row: 2, Boxes: []box{{ID: "other", Label: name, State: statePlanned}}},
	}}
}

// contain puts the boxes of the left panel in the first one, with a labelled line between them.
func contain(f *figure) {
	b := f.Panels[1].Boxes
	b[0].Owns = []string{"session"}
	b[1].In, b[2].In = b[0].ID, b[0].ID
	b[2].Refs[0].Label = text{EN: "a", KO: "가"}
}

// surround adds a start, a frame and a line to the side.
func surround(f *figure) {
	name := text{EN: "a", KO: "가"}
	f.Start = start{Label: name, To: []startLine{{Panel: "top", Label: name}}}
	f.Frames = [][]string{{"left", "right"}}
	f.Panels[1].Group, f.Panels[1].Uses = groupLink, []string{"right"}
	f.Panels[0].Group, f.Panels[0].Uses, f.Panels[0].Boxes[0].Refs = groupRecord, []string{"right"}, nil
}

func testFlow() *figure {
	name := text{EN: "a", KO: "가"}
	return &figure{
		Title: name, Enum: "SessionState", Lanes: []lane{{ID: "user", Label: name}},
		Steps: []step{{ID: "one", Lane: "user", Label: name, State: stateExists, Operation: "createSession", Result: "RUNNING"}},
	}
}

func TestCheckReportsWhatTheSchemaDoesNotHave(t *testing.T) {
	top := func(f *figure) *box { return &f.Panels[0].Boxes[0] }
	low := func(f *figure) *box { return &f.Panels[1].Boxes[0] }
	tests := []struct {
		name   string
		figure *figure
		change func(*figure)
		want   []string
	}{
		{"panels that match", testPanels(), func(*figure) {}, nil},
		{"flow that matches", testFlow(), func(*figure) {}, nil},
		{"two lanes of one id", testFlow(), func(f *figure) { f.Lanes = append(f.Lanes, f.Lanes[0]) }, []string{`the id "user" is empty or used twice`}},
		{"removed type", testPanels(), func(f *figure) { low(f).Type = "Gone" }, []string{"project: the schema has no type Gone"}},
		{"removed field", testPanels(), func(f *figure) { top(f).Refs[0].Field = "gone" }, []string{`session: the type Session has no field "gone"`}},
		{"planned type that was added", testPanels(), func(f *figure) { low(f).State = statePlanned }, []string{"project: planned, but the schema has the type Project: update its state"}},
		{"unknown target", testPanels(), func(f *figure) { top(f).Refs[0].To = "gone" }, []string{`session: refers to "gone", which is no box`}},
		{"panel past the last column", testPanels(), func(f *figure) { f.Panels[2].Span = columns }, []string{"right: is outside the columns"}},
		{"panels on one place", testPanels(), func(f *figure) { f.Panels[2].Col = 1 }, []string{"right: overlaps another panel"}},
		{"panel that depends on the one beside it", testPanels(), func(f *figure) { f.Panels[2].Boxes[0].Refs = []ref{{To: "project"}} }, []string{"other: refers to project, but the panel right does not use left"}},
		{"box after an external one", testPanels(), func(f *figure) { low(f).External = true }, []string{"middle: comes after an external box"}},
		{"text in one language", testPanels(), func(f *figure) { low(f).Note.EN = "only" }, []string{"project: a text has only one language"}},
		{"field drawn as an entity", testPanels(), func(f *figure) { low(f).Type = "Part" }, []string{"project: the type Part is a field: set its kind"}},
		{"dangling field with an id of its own", testPanels(), func(f *figure) {
			f.Panels = f.Panels[:1]
			f.Panels[0].Group, f.Panels[0].Uses = groupRecord, nil
			top(f).Type, top(f).Kind, top(f).Of, top(f).Refs = "Part", kindDangling, []string{"Session"}, nil
		}, nil},
		{"line that goes up", testPanels(), func(f *figure) {
			low(f).Type, low(f).Refs = "Session", []ref{{Field: "project", To: "middle", Member: true}}
		}, []string{"project: the line to middle goes up: move the box, or set member"}},
		{"panel that uses the one beside it", testPanels(), func(f *figure) { f.Panels[1].Uses = []string{"right"} }, []string{"left: the group organization may not depend on resource"}},
		{"panels that use each other", testPanels(), func(f *figure) {
			f.Panels[1].Group, f.Panels[2].Group, f.Panels[0].Uses = groupWork, groupWork, []string{"left"}
			f.Panels[1].Uses, f.Panels[2].Uses = []string{"right"}, []string{"left"}
		}, []string{"left: the line to right does not go down or beside: move the panel, or split the figure", "right: the line to left does not go down or beside: move the panel, or split the figure"}},
		{"start and frame", testPanels(), surround, nil},
		{"start below the first row", testPanels(), func(f *figure) { f.Start.To = []startLine{{Panel: "left"}} }, []string{"left: the start goes to the first row only"}},
		{"frame of panels apart", testPanels(), func(f *figure) { f.Frames = [][]string{{"top", "right"}} }, []string{"right: is not right of top in the same row, so no frame can join them"}},
		{"panel without a group", testPanels(), func(f *figure) { f.Panels[2].Group, f.Panels[0].Uses = "", []string{"left"} }, []string{`right: unknown group ""`}},
		{"group that may not depend on the other", testPanels(), func(f *figure) { f.Panels[0].Group = groupResource }, []string{"top: the group resource may not depend on organization"}},
		{"owner that is not above", testPanels(), func(f *figure) { low(f).Kind, low(f).Owner = kindField, "last" }, []string{`project: the owner "last" is not above it, or it is an entity`}},
		{"field of nothing", testPanels(), func(f *figure) { low(f).Kind = kindField }, []string{"project: a field has either an owner or of"}},
		{"dangling field in another group", testPanels(), func(f *figure) { low(f).Type, low(f).Kind, low(f).Of = "Part", kindDangling, []string{"Session"} }, nil},
		{"removed type of a field", testPanels(), func(f *figure) { low(f).Kind, low(f).Of = kindField, []string{"Gone"} }, []string{"project: the schema has no type Gone"}},
		{"unknown kind", testPanels(), func(f *figure) { low(f).Kind = "gone" }, []string{`project: unknown kind "gone"`}},
		{"contained boxes", testPanels(), contain, nil},
		{"contained box away from its container", testPanels(), func(f *figure) { f.Panels[1].Boxes[2].In = "project" }, []string{`last: does not follow "project", which contains it`}},
		{"panel without a box", testPanels(), func(f *figure) { f.Panels[2].Boxes = nil }, []string{"right: has no box"}},
		{"frame without a panel", testPanels(), func(f *figure) { f.Frames = [][]string{{}} }, []string{"a frame has no panel"}},
		{"unknown mark", testPanels(), func(f *figure) { low(f).Owns = []string{"gone"} }, []string{`project: owns "gone", which is no box`}},
		{"removed relation", testPanels(), func(f *figure) { low(f).With = []string{"Gone"} }, []string{"project: the schema has no type Gone"}},
		{"removed mutation", testFlow(), func(f *figure) { f.Steps[0].Operation = "gone" }, []string{"one: the schema has no mutation gone"}},
		{"removed state", testFlow(), func(f *figure) { f.Steps[0].Result = "GONE" }, []string{"one: the enum SessionState has no value GONE"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.change(tt.figure)
			if got := tt.figure.check(testSchema()); !slices.Equal(got, tt.want) {
				t.Errorf("check() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGroupsReportsTheReferencesWithoutAnException(t *testing.T) {
	up := reference{from: "Project", field: "session", to: "Session"}
	excepted := testPanels()
	excepted.Panels[1].Boxes = excepted.Panels[1].Boxes[:2]
	excepted.Exceptions = []exception{{Type: "Project", Field: "session"}}
	plain := testPanels()
	plain.Panels[1].Boxes = plain.Panels[1].Boxes[:2]
	two := testPanels()
	two.Panels[1].Boxes[1] = box{ID: "again", Type: "Project", State: statePartial}
	two.Panels[1].Boxes = two.Panels[1].Boxes[:2]
	tests := []struct {
		name string
		f    *figure
		refs []reference
		want []string
	}{
		{"reference that goes down", plain, []reference{{from: "Session", field: "project", to: "Project"}}, nil},
		{"reference that goes up", plain, []reference{up}, []string{"Project.session: the group organization may not depend on work: settle it in a BEP, then add an exception"}},
		{"exception", excepted, []reference{up}, nil},
		{"exception that is not needed", excepted, nil, []string{"Project.session: the exception is not needed"}},
		{"type in two states", two, nil, []string{"again: the type Project has another state or kind in another box"}},
		{"type in two groups", testPanels(), nil, []string{"last: the type Session is in the groups work and organization"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := groups([]*figure{tt.f}, tt.refs); !slices.Equal(got, tt.want) {
				t.Errorf("groups() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReferencesAreTheObjectsAndTheBareIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.graphql")
	const src = `type VFolder { id: ID! name: String! }
type Rule { vfolderId: ID! vfolder: VFolder }
type Mount { vfolder: VFolder! }
type Bare { vfolderId: ID! otherId: ID! }
type Many { vfolders: [VFolder!]! }`
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	api, err := loadSchema(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []reference
	for _, r := range api.refs {
		if r.to == "VFolder" {
			got = append(got, r)
		}
	}
	want := []reference{{"Rule", "vfolder", "VFolder"}, {"Mount", "vfolder", "VFolder"}, {"Bare", "vfolderId", "VFolder"}}
	if !slices.Equal(got, want) {
		t.Errorf("references() = %v, want %v", got, want)
	}
}

func TestUndrawnNamesTheNodeTypesOfNoFigure(t *testing.T) {
	s := testSchema()
	for _, name := range []string{"Session", "Project", "Missing"} {
		s[name] = map[string]bool{nodeMark: true}
	}
	if got, want := s.undrawn([]*figure{testPanels()}), []string{"no figure has the type Missing"}; !slices.Equal(got, want) {
		t.Errorf("undrawn() = %q, want %q", got, want)
	}
}

func TestDrawIsValidXMLAndRepeatable(t *testing.T) {
	contained := testPanels()
	contain(contained)
	surrounded := testPanels()
	surround(surrounded)
	for _, f := range []*figure{testPanels(), contained, surrounded, testFlow(), testSketch()} {
		for _, l := range []language{english, korean} {
			svg := f.draw(l, nil)
			if svg != f.draw(l, nil) {
				t.Error("two drawings of the same data differ")
			}
			d := xml.NewDecoder(strings.NewReader(svg))
			for {
				_, err := d.Token()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatalf("invalid XML: %v", err)
				}
			}
		}
	}
}

func TestTheBoxOfAnEntityNamesTheFieldsDrawnElsewhere(t *testing.T) {
	name := func(s string) text { return text{EN: s, KO: s} }
	away := &figure{Panels: []panel{{ID: "records", Group: groupRecord, Label: name("records"), Col: 1, Row: 1, Boxes: []box{
		{ID: "log", Kind: kindDangling, Of: []string{"Session"}, Label: name("the log"), State: stateExists},
		{ID: "chart", Kind: kindField, Of: []string{"Session"}, Label: name("the chart"), State: statePlanned},
		{ID: "label", Kind: kindField, Of: []string{every}, Label: name("the label"), State: stateExists},
	}}}}
	f := &figure{Panels: []panel{{ID: "work", Group: groupWork, Label: name("work"), Col: 1, Row: 1, Boxes: []box{
		{ID: "session", Type: "Session", Label: name("session"), State: stateExists},
		{ID: "kernel", Kind: kindField, Owner: "session", Label: name("the kernel"), State: stateExists},
	}}}}
	svg := f.draw(english, belongings([]*figure{away, f}))
	chart, log := strings.Index(svg, "the chart (planned)"), strings.Index(svg, "the log")
	if chart < 0 || log < chart {
		t.Errorf("the marks are at %d and %d, want the field, then the dangling one", chart, log)
	}
	if n := strings.Count(svg, "the kernel"); n != 1 {
		t.Errorf("the field drawn below its entity is named %d times, want 1", n)
	}
	if strings.Contains(svg, "the label") {
		t.Error("a field of every entity is named in the box of one")
	}
}

func TestAFieldOfAnEntityWithoutATypeMarksNoOtherBox(t *testing.T) {
	f := &figure{Panels: []panel{{Boxes: []box{
		{ID: "planned"},
		{ID: "part", Kind: kindField, Owner: "planned"},
	}}}}
	if got := belongings([]*figure{f}); len(got) != 0 {
		t.Errorf("belongings = %v, want none", got)
	}
}

func testSketch() *figure {
	name := text{EN: "a & b", KO: "가"}
	return &figure{Title: name, Sketch: &sketch{
		Height: 200,
		Boxes: []sketchBox{
			{ID: "one", Kind: kindEntity, X: 10, Y: 10, W: 200, H: 60, Label: name, Notes: []text{name}},
			{ID: "two", Kind: kindDangling, X: 10, Y: 100, W: 200, H: 60, Label: name},
		},
		Lines: []sketchPath{{Kind: lineRefers, Path: "M100 100 V74"}},
		Texts: []sketchText{{X: 10, Y: 190, Title: true, Label: name}},
	}}
}

func TestCheckReportsWhatASketchCannotDraw(t *testing.T) {
	if got := testSketch().check(testSchema()); len(got) != 0 {
		t.Fatalf("problems of a right sketch: %v", got)
	}
	for _, tt := range []struct {
		name   string
		change func(*sketch)
		want   string
	}{
		{"an unknown kind", func(s *sketch) { s.Boxes[0].Kind = "other" }, `one: unknown kind "other"`},
		{"a box outside", func(s *sketch) { s.Boxes[0].X = width }, "one: the box is outside the figure"},
		{"a box too low", func(s *sketch) { s.Boxes[0].H = 30 }, "one: the box is too low for its notes"},
		{"a text too wide", func(s *sketch) { s.Boxes[1].Label.EN = strings.Repeat("w", 60) }, "wider than the box"},
		{"an id used twice", func(s *sketch) { s.Boxes[1].ID = "one" }, `the id "one" is empty or used twice`},
		{"an unknown line", func(s *sketch) { s.Lines[0].Kind = "other" }, `unknown kind of line "other"`},
		{"a path that is no path", func(s *sketch) { s.Lines[0].Path = "M1 1 L2 2" }, `the path "M1 1 L2 2" is not of M, H and V`},
		{"a text of one language", func(s *sketch) { s.Texts[0].Label.KO = "" }, "10,190: a text has only one language"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := testSketch()
			tt.change(f.Sketch)
			if got := strings.Join(f.check(testSchema()), "; "); !strings.Contains(got, tt.want) {
				t.Errorf("problems = %q, want %q", got, tt.want)
			}
		})
	}
	both := testFlow()
	both.Sketch = testSketch().Sketch
	if got := strings.Join(both.check(testSchema()), "; "); !strings.Contains(got, "one of panels, steps and a sketch") {
		t.Errorf("problems of steps with a sketch = %q", got)
	}
}
