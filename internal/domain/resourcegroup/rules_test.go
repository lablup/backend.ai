package resourcegroup_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

func TestCreateInputValidate(t *testing.T) {
	cases := []struct {
		name string
		in   resourcegroup.CreateInput
		ok   bool
	}{
		{"name only", resourcegroup.CreateInput{Name: "gpu"}, true},
		{"empty name", resourcegroup.CreateInput{}, false},
		{"long name", resourcegroup.CreateInput{Name: strings.Repeat("a", 65)}, false},
		{"long description", resourcegroup.CreateInput{Name: "a", Description: new(strings.Repeat("d", 513))}, false},
		{"empty session types", resourcegroup.CreateInput{Name: "a", AllowedSessionTypes: []resourcegroup.SessionType{}}, false},
		{"unknown session type", resourcegroup.CreateInput{Name: "a", AllowedSessionTypes: []resourcegroup.SessionType{"system"}}, false},
		{"repeated session type", resourcegroup.CreateInput{Name: "a", AllowedSessionTypes: []resourcegroup.SessionType{"batch", "batch"}}, false},
		{"session types", resourcegroup.CreateInput{Name: "a", AllowedSessionTypes: []resourcegroup.SessionType{"batch", "inference"}}, true},
	}
	for _, c := range cases {
		err := c.in.Validate()
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %v", c.name, err, c.ok)
		}
		if err != nil && !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: err = %v, want InvalidInput", c.name, err)
		}
	}
}

func TestUpdateInput(t *testing.T) {
	if !(resourcegroup.UpdateInput{}).IsEmpty() {
		t.Error("an input with no field is empty")
	}
	off := false
	for name, in := range map[string]resourcegroup.UpdateInput{
		"is_active":   {IsActive: &off},
		"description": {Description: patch.Null[string]()},
		"profile":     {SessionProfileID: patch.Null[entity.SessionProfileID]()},
		"types":       {AllowedSessionTypes: []resourcegroup.SessionType{"batch"}},
	} {
		if in.IsEmpty() {
			t.Errorf("%s: an input that sets a field is not empty", name)
		}
	}
	if err := (resourcegroup.UpdateInput{Description: patch.Set(strings.Repeat("d", 513))}).Validate(); err == nil {
		t.Error("a long description is invalid")
	}
}

func TestValidateBulkIDs(t *testing.T) {
	id := func() entity.ResourceGroupID { return entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())) }
	a := id()
	if err := resourcegroup.ValidateBulkIDs(errcode.Purge, nil); err == nil {
		t.Error("no id is invalid")
	}
	if err := resourcegroup.ValidateBulkIDs(errcode.Purge, []entity.ResourceGroupID{a, a}); err == nil {
		t.Error("a repeated id is invalid")
	}
	many := make([]entity.ResourceGroupID, resourcegroup.MaxBulkItems+1)
	for i := range many {
		many[i] = id()
	}
	if err := resourcegroup.ValidateBulkIDs(errcode.Purge, many); err == nil {
		t.Error("over the limit is invalid")
	}
	if err := resourcegroup.ValidateBulkIDs(errcode.Purge, many[:2]); err != nil {
		t.Errorf("two ids: %v", err)
	}
}

func TestNetworkDriverNameFormat(t *testing.T) {
	for name, ok := range map[string]bool{"kubernetes": true, "k8s-1.v_2": true, "0a": true, "": false, "-a": false, ".a": false, "A": false, "a b": false, "a/b": false} {
		err := resourcegroup.CreateInput{Name: "g", NetworkDriver: &name}.Validate()
		if (err == nil) != ok {
			t.Errorf("driver %q: err = %v, want ok = %v", name, err, ok)
		}
	}
}

func TestNodeLabelValuesValidate(t *testing.T) {
	cluster := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	tooMany := make([]string, resourcegroup.MaxNodeLabelValues+1)
	for i := range tooMany {
		tooMany[i] = "v" + strconv.Itoa(i)
	}
	for name, values := range map[string][]string{
		"repeated": {"a", "a"}, "empty": {""}, "format": {"a b"}, "start": {"-a"},
		"long": {strings.Repeat("a", 64)}, "too many": tooMany,
	} {
		create := resourcegroup.CreateInput{Name: "g", ExecutionEnvironmentID: &cluster, NodeLabelValues: values}
		update := resourcegroup.UpdateInput{NodeLabelValues: values}
		if err := create.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("create %s: %v, want invalid input", name, err)
		}
		if err := update.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("update %s: %v, want invalid input", name, err)
		}
	}
	valid := []string{"a", "A-b_c.9", strings.Repeat("a", 63)}
	if err := (resourcegroup.CreateInput{Name: "g", ExecutionEnvironmentID: &cluster, NodeLabelValues: valid}).Validate(); err != nil {
		t.Errorf("valid values: %v", err)
	}
	if err := (resourcegroup.CreateInput{Name: "g", NodeLabelValues: valid}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("values without a cluster: %v, want invalid input", err)
	}
}
