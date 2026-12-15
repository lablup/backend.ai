package metricpresetcategory_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func TestCreateInputName(t *testing.T) {
	cases := []struct {
		name  string
		input string
		ok    bool
	}{
		{"one character", "a", true},
		{"at the limit", strings.Repeat("あ", metricpresetcategory.MaxNameLength), true},
		{"empty", "", false},
		{"over the limit", strings.Repeat("a", metricpresetcategory.MaxNameLength+1), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := metricpresetcategory.CreateInput{Name: c.input}.Validate()
			if c.ok != (err == nil) {
				t.Fatalf("Validate() = %v, want ok %v", err, c.ok)
			}
			if err != nil && !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("error %v is not InvalidInput", err)
			}
		})
	}
}

func TestUpdateInput(t *testing.T) {
	if !(metricpresetcategory.UpdateInput{}).IsEmpty() {
		t.Fatal("the zero input changes a field")
	}
	if (metricpresetcategory.UpdateInput{Description: patch.Null[string]()}).IsEmpty() {
		t.Fatal("a null description changes nothing")
	}
	if err := (metricpresetcategory.UpdateInput{Name: patch.Null[string]()}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a null name = %v, want InvalidInput", err)
	}
	if err := (metricpresetcategory.UpdateInput{Name: patch.Set("")}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an empty name = %v, want InvalidInput", err)
	}
	if err := (metricpresetcategory.UpdateInput{Name: patch.Set("web")}).Validate(); err != nil {
		t.Fatalf("a name = %v", err)
	}
}

func TestValidateBulkIDs(t *testing.T) {
	id := func() entity.MetricPresetCategoryID {
		return entity.NewID[entity.MetricPresetCategoryKind](uuid.Must(uuid.NewV7()))
	}
	same := id()
	many := make([]entity.MetricPresetCategoryID, metricpresetcategory.MaxBulkItems+1)
	for i := range many {
		many[i] = id()
	}
	cases := map[string]struct {
		ids []entity.MetricPresetCategoryID
		ok  bool
	}{
		"none":       {nil, false},
		"one":        {[]entity.MetricPresetCategoryID{id()}, true},
		"repeated":   {[]entity.MetricPresetCategoryID{same, same}, false},
		"at limit":   {many[:metricpresetcategory.MaxBulkItems], true},
		"over limit": {many, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := metricpresetcategory.ValidateBulkIDs(errcode.Purge, c.ids)
			if c.ok != (err == nil) {
				t.Fatalf("ValidateBulkIDs = %v, want ok %v", err, c.ok)
			}
		})
	}
}
