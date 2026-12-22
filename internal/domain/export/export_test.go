package export_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/export"
)

type item struct{ name string }

type column string

func (c column) Cell(i item) string { return export.Text(i.name) + string(c) }

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		"":           "",
		"plain":      "plain",
		"=SUM(A1)":   "'=SUM(A1)",
		"+1":         "'+1",
		"-1":         "'-1",
		"@cmd":       "'@cmd",
		"\tx":        "'\tx",
		"\rx":        "'\rx",
		"a=b":        "a=b",
		"한글":         "한글",
		"한=글":        "한=글",
		"'=already":  "'=already",
		" =1":        "' =1",
		"  \u00a0+1": "'  \u00a0+1",
		"\u3000-1":   "'\u3000-1",
		"＝1":         "'＝1",
		"＋1":         "'＋1",
		"－1":         "'－1",
		"＠x":         "'＠x",
		"  plain":    "  plain",
		"   ":        "   ",
	} {
		if got := export.Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCells(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("KST", 9*60*60))
	if got := export.Time(at); got != "2026-01-01T18:04:05Z" {
		t.Errorf("Time = %q, want the UTC time", got)
	}
	if got := export.OptTime(nil); got != "" {
		t.Errorf("OptTime(nil) = %q, want empty", got)
	}
	if got := export.Bool(true); got != "true" {
		t.Errorf("Bool = %q", got)
	}
	if got := export.Int(42); got != "42" {
		t.Errorf("Int = %q", got)
	}
}

func TestParseEncoding(t *testing.T) {
	for in, want := range map[string]export.Encoding{
		"": export.EncodingUTF8, "utf-8": export.EncodingUTF8, "utf-8-bom": export.EncodingUTF8BOM,
	} {
		got, err := export.ParseEncoding(in)
		if err != nil || got != want {
			t.Errorf("ParseEncoding(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	if _, err := export.ParseEncoding("euc-kr"); err == nil {
		t.Error("an unknown encoding was accepted")
	}
}

func TestFields(t *testing.T) {
	fs := export.Fields[item, column]{"b", "a"}
	if got := strings.Join(fs.Header(), ","); got != "b,a" {
		t.Errorf("Header = %q, want the order given", got)
	}
	if got := strings.Join(fs.Row(item{name: "x"}), ","); got != "xb,xa" {
		t.Errorf("Row = %q", got)
	}
	if err := fs.Check(); err != nil {
		t.Errorf("Check = %v", err)
	}
	if err := (export.Fields[item, column]{}).Check(); err == nil {
		t.Error("no field was accepted")
	}
	if err := (export.Fields[item, column]{"a", "a"}).Check(); err == nil {
		t.Error("a field twice was accepted")
	}
}

func TestSummary(t *testing.T) {
	type filter struct {
		Name  *string `json:"name"`
		State *string `json:"state"`
	}
	state := "ready"
	got := export.Request{Fields: []string{"id", "name"}, Limit: 5, Filter: export.Conditions(filter{State: &state})}.Summary()
	if want := `fields=[id name], limit=5, filter={"state":"ready"}`; got != want {
		t.Errorf("Summary = %q, want %q", got, want)
	}
	if got := (export.Request{Fields: []string{"id"}, Filter: export.Conditions(filter{})}).Summary(); got != "fields=[id]" {
		t.Errorf("Summary of an empty filter = %q", got)
	}
	long := strings.Repeat("한", 400)
	got = export.Request{Fields: []string{"id"}, Filter: export.Conditions(filter{Name: &long})}.Summary()
	if !strings.HasSuffix(got, "...") || strings.ToValidUTF8(got, "?") != got {
		t.Errorf("Summary of a long filter = %q, want valid UTF-8 cut with an ellipsis", got)
	}
}

func TestConditionsPrunesNested(t *testing.T) {
	type leaf struct {
		Equals *string `json:"equals"`
	}
	type filter struct {
		Name *leaf    `json:"name"`
		And  []filter `json:"AND"`
	}
	v := "x"
	got := export.Conditions(filter{Name: &leaf{}, And: []filter{{}, {Name: &leaf{Equals: &v}}}})
	if want := `{"AND":[{"name":{"equals":"x"}}]}`; got != want {
		t.Errorf("Conditions = %q, want %q", got, want)
	}
}

func TestEmpty(t *testing.T) {
	s := export.Empty[item]()
	if s.Total() != 0 {
		t.Fatalf("Total = %d", s.Total())
	}
	rows, err := s.Rows(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() || rows.Err() != nil {
		t.Error("an empty stream has a row")
	}
}
