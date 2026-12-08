package domainsrest_test

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/domains/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// tagLimits returns the min and max of a validate tag value.
func tagLimits(t *testing.T, tag string) (lo, hi int) {
	t.Helper()
	for _, tok := range strings.Split(tag, ",") {
		name, val, _ := strings.Cut(tok, "=")
		if name != "min" && name != "max" {
			continue
		}
		n, err := strconv.Atoi(val)
		if err != nil {
			t.Fatalf("tag %q: %v", tag, err)
		}
		if name == "min" {
			lo = n
		} else {
			hi = n
		}
	}
	return lo, hi
}

// The name of a domain is an entity.DomainName. The length limit of the schema, which
// code generation puts in the validate tag, is the limit of its Parse function.
func TestNameLimitEqualsTheGoConstant(t *testing.T) {
	for name, typ := range map[string]reflect.Type{
		"create": reflect.TypeFor[gen.CreateDomainInput](),
		"update": reflect.TypeFor[gen.UpdateDomainInput](),
	} {
		t.Run(name, func(t *testing.T) {
			f, ok := typ.FieldByName("Name")
			if !ok {
				t.Fatal("no Name field")
			}
			lo, hi := tagLimits(t, f.Tag.Get("validate"))
			if lo != 1 || hi != entity.MaxDomainNameLength {
				t.Fatalf("validate tag %q: min=%d max=%d, want min=1 max=%d (entity.MaxDomainNameLength)", f.Tag.Get("validate"), lo, hi, entity.MaxDomainNameLength)
			}
			if _, err := entity.ParseDomainName(strings.Repeat("a", hi)); err != nil {
				t.Fatalf("a name of the tag maximum is rejected by ParseDomainName: %v", err)
			}
			if _, err := entity.ParseDomainName(strings.Repeat("a", hi+1)); err == nil {
				t.Fatal("a name over the tag maximum is accepted by ParseDomainName")
			}
		})
	}
}

// distinctIDs returns n different ids.
func distinctIDs(n int) []uuid.UUID {
	ids := make([]uuid.UUID, n)
	for i := range ids {
		ids[i] = uuid.MustParse(fmt.Sprintf("0192f4a0-0000-7000-8000-%012d", i+1))
	}
	return ids
}

// distinctItems returns n update items with different ids.
func distinctItems(n int) []gen.PartialBulkUpdateDomainItemInput {
	items := make([]gen.PartialBulkUpdateDomainItemInput, n)
	for i, id := range distinctIDs(n) {
		items[i] = gen.PartialBulkUpdateDomainItemInput{Id: &id, Input: &gen.UpdateDomainInput{}}
	}
	return items
}

// A partial bulk request takes at most 100 ids or items.
func TestPartialBulkInputsMaximum(t *testing.T) {
	cases := []struct {
		name string
		in   any
		ok   bool
	}{
		{"delete 100", gen.PartialBulkDeleteDomainInput{Ids: distinctIDs(100)}, true},
		{"delete 101", gen.PartialBulkDeleteDomainInput{Ids: distinctIDs(101)}, false},
		{"restore 100", gen.PartialBulkRestoreDomainInput{Ids: distinctIDs(100)}, true},
		{"restore 101", gen.PartialBulkRestoreDomainInput{Ids: distinctIDs(101)}, false},
		{"purge 100", gen.PartialBulkPurgeDomainInput{Ids: distinctIDs(100)}, true},
		{"purge 101", gen.PartialBulkPurgeDomainInput{Ids: distinctIDs(101)}, false},
		{"update 100", gen.PartialBulkUpdateDomainInput{Items: distinctItems(100)}, true},
		{"update 101", gen.PartialBulkUpdateDomainInput{Items: distinctItems(101)}, false},
	}
	v := validate.New()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := v.Struct(c.in); (err == nil) != c.ok {
				t.Fatalf("Struct = %v, want ok=%v", err, c.ok)
			}
		})
	}
}

// The partial bulk requests take at least one id, a domain at most once, and check the
// update input of each item.
func TestPartialBulkInputs(t *testing.T) {
	a := uuid.MustParse("0192f4a0-0000-7000-8000-000000000001")
	b := uuid.MustParse("0192f4a0-0000-7000-8000-000000000002")
	ok := "new-name"
	long := strings.Repeat("a", entity.MaxDomainNameLength+1)
	cases := []struct {
		name string
		in   any
		ok   bool
	}{
		{"delete one", gen.PartialBulkDeleteDomainInput{Ids: []uuid.UUID{a}}, true},
		{"delete two", gen.PartialBulkDeleteDomainInput{Ids: []uuid.UUID{a, b}}, true},
		{"delete empty", gen.PartialBulkDeleteDomainInput{Ids: []uuid.UUID{}}, false},
		{"delete unset", gen.PartialBulkDeleteDomainInput{}, false},
		{"delete repeats an id", gen.PartialBulkDeleteDomainInput{Ids: []uuid.UUID{a, b, a}}, false},
		{"restore empty", gen.PartialBulkRestoreDomainInput{Ids: []uuid.UUID{}}, false},
		{"restore repeats an id", gen.PartialBulkRestoreDomainInput{Ids: []uuid.UUID{a, a}}, false},
		{"purge one", gen.PartialBulkPurgeDomainInput{Ids: []uuid.UUID{a}}, true},
		{"purge empty", gen.PartialBulkPurgeDomainInput{Ids: []uuid.UUID{}}, false},
		{"purge repeats an id", gen.PartialBulkPurgeDomainInput{Ids: []uuid.UUID{b, b}}, false},
		{"update one", gen.PartialBulkUpdateDomainInput{Items: []gen.PartialBulkUpdateDomainItemInput{{Id: &a, Input: &gen.UpdateDomainInput{Name: &ok}}}}, true},
		{"update two", gen.PartialBulkUpdateDomainInput{Items: []gen.PartialBulkUpdateDomainItemInput{{Id: &a, Input: &gen.UpdateDomainInput{}}, {Id: &b, Input: &gen.UpdateDomainInput{}}}}, true},
		{"update empty", gen.PartialBulkUpdateDomainInput{Items: []gen.PartialBulkUpdateDomainItemInput{}}, false},
		{"update repeats an id", gen.PartialBulkUpdateDomainInput{Items: []gen.PartialBulkUpdateDomainItemInput{{Id: &a, Input: &gen.UpdateDomainInput{}}, {Id: &a, Input: &gen.UpdateDomainInput{Name: &ok}}}}, false},
		{"update with a name over the limit", gen.PartialBulkUpdateDomainInput{Items: []gen.PartialBulkUpdateDomainItemInput{{Id: &a, Input: &gen.UpdateDomainInput{Name: &long}}}}, false},
	}
	v := validate.New()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := v.Struct(c.in); (err == nil) != c.ok {
				t.Fatalf("Struct(%+v) = %v, want ok=%v", c.in, err, c.ok)
			}
		})
	}
}

// A partial bulk link and unlink take at least one and at most 100 pairs, a pair at most once
// (the same domain with another registry is another pair), and a missing list is rejected.
func TestRegistryRelationsInput(t *testing.T) {
	pair := func(d, r int) gen.DomainContainerRegistryPairInput {
		return gen.DomainContainerRegistryPairInput{
			DomainId:            uuid.MustParse(fmt.Sprintf("0192f4a0-0000-7000-8000-%012d", d)),
			ContainerRegistryId: uuid.MustParse(fmt.Sprintf("0192f4a0-0001-7000-8000-%012d", r)),
		}
	}
	pairs := func(n int) []gen.DomainContainerRegistryPairInput {
		out := make([]gen.DomainContainerRegistryPairInput, n)
		for i := range out {
			out[i] = pair(1, i+1)
		}
		return out
	}
	cases := []struct {
		name  string
		items []gen.DomainContainerRegistryPairInput
		ok    bool
	}{
		{"one", pairs(1), true},
		{"one domain with two registries", []gen.DomainContainerRegistryPairInput{pair(1, 1), pair(1, 2)}, true},
		{"empty", []gen.DomainContainerRegistryPairInput{}, false},
		{"missing", nil, false},
		{"100", pairs(100), true},
		{"101", pairs(101), false},
		{"repeats a pair", []gen.DomainContainerRegistryPairInput{pair(1, 1), pair(2, 1), pair(1, 1)}, false},
	}
	v := validate.New()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			link := gen.PartialBulkLinkDomainContainerRegistryInput{Items: c.items}
			if err := v.Struct(link); (err == nil) != c.ok {
				t.Fatalf("link: Struct = %v, want ok=%v", err, c.ok)
			}
			unlink := gen.PartialBulkUnlinkDomainContainerRegistryInput{Items: c.items}
			if err := v.Struct(unlink); (err == nil) != c.ok {
				t.Fatalf("unlink: Struct = %v, want ok=%v", err, c.ok)
			}
		})
	}
}

// The `in` and `not_in` of an enum filter hold at least one value, so a filter that matches
// nothing is rejected.
func TestEnumFilterRejectsEmptyLists(t *testing.T) {
	purged := gen.Purged
	ready := gen.Ready
	states := func(f gen.DomainStateEnumFilter) gen.AdminDomainFilter { return gen.AdminDomainFilter{State: &f} }
	desired := func(f gen.DomainDesiredStateEnumFilter) gen.AdminDomainFilter {
		return gen.AdminDomainFilter{DesiredState: &f}
	}
	cases := []struct {
		name string
		in   gen.AdminDomainFilter
		ok   bool
	}{
		{"unset", gen.AdminDomainFilter{}, true},
		{"state equals", states(gen.DomainStateEnumFilter{Equals: &ready}), true},
		{"state not equals", states(gen.DomainStateEnumFilter{NotEquals: &ready}), true},
		{"state in one", states(gen.DomainStateEnumFilter{In: &[]gen.DomainState{ready}}), true},
		{"state not in one", states(gen.DomainStateEnumFilter{NotIn: &[]gen.DomainState{ready}}), true},
		{"empty state in", states(gen.DomainStateEnumFilter{In: &[]gen.DomainState{}}), false},
		{"empty state not in", states(gen.DomainStateEnumFilter{NotIn: &[]gen.DomainState{}}), false},
		{"desired state equals", desired(gen.DomainDesiredStateEnumFilter{Equals: &purged}), true},
		{"desired state in one", desired(gen.DomainDesiredStateEnumFilter{In: &[]gen.DomainDesiredState{purged}}), true},
		{"empty desired state in", desired(gen.DomainDesiredStateEnumFilter{In: &[]gen.DomainDesiredState{}}), false},
		{"empty desired state not in", desired(gen.DomainDesiredStateEnumFilter{NotIn: &[]gen.DomainDesiredState{}}), false},
		{"AND of one", gen.AdminDomainFilter{AND: &[]gen.AdminDomainFilter{{}}}, true},
		{"empty AND", gen.AdminDomainFilter{AND: &[]gen.AdminDomainFilter{}}, false},
		{"empty OR", gen.AdminDomainFilter{OR: &[]gen.AdminDomainFilter{}}, false},
		{"empty NOT", gen.AdminDomainFilter{NOT: &[]gen.AdminDomainFilter{}}, false},
		{"empty state in in a nested filter", gen.AdminDomainFilter{OR: &[]gen.AdminDomainFilter{states(gen.DomainStateEnumFilter{In: &[]gen.DomainState{}})}}, false},
	}
	v := validate.New()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := v.Struct(c.in); (err == nil) != c.ok {
				t.Fatalf("Struct(%+v) = %v, want ok=%v", c.in, err, c.ok)
			}
		})
	}
}

// DomainFilter, the filter a nested list takes, rejects an empty list in an enum filter
// as well.
func TestDomainFilterRejectsEmptyEnumLists(t *testing.T) {
	v := validate.New()
	if err := v.Struct(gen.DomainFilter{DesiredState: &gen.DomainDesiredStateEnumFilter{In: &[]gen.DomainDesiredState{}}}); err == nil {
		t.Fatal("an empty desired_state.in passed")
	}
	if err := v.Struct(gen.DomainFilter{State: &gen.DomainStateEnumFilter{NotIn: &[]gen.DomainState{}}}); err == nil {
		t.Fatal("an empty state.not_in passed")
	}
	ok := gen.DomainFilter{
		DesiredState: &gen.DomainDesiredStateEnumFilter{In: &[]gen.DomainDesiredState{gen.Purged}},
		State:        &gen.DomainStateEnumFilter{NotIn: &[]gen.DomainState{gen.Deleted}},
	}
	if err := v.Struct(ok); err != nil {
		t.Fatal(err)
	}
}

// The order input accepts exactly one key. gqlparser does not check that for a value sent
// in a variable, so the validate tags do: one field set passes, none and two fail.
func TestOrderByAcceptsExactlyOneKey(t *testing.T) {
	asc := gen.Asc
	cases := []struct {
		name string
		in   gen.DomainOrderBy
		ok   bool
	}{
		{"none", gen.DomainOrderBy{}, false},
		{"one", gen.DomainOrderBy{Name: &asc}, true},
		{"two", gen.DomainOrderBy{Name: &asc, CreatedAt: &asc}, false},
		{"all", gen.DomainOrderBy{Name: &asc, CreatedAt: &asc, UpdatedAt: &asc}, false},
	}
	v := validate.New()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := v.Struct(c.in); (err == nil) != c.ok {
				t.Fatalf("Struct(%+v) = %v, want ok=%v", c.in, err, c.ok)
			}
		})
	}
}
