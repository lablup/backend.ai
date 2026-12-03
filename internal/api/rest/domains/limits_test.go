package domainsrest_test

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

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

// An empty intent list matches nothing, so the filter rejects it.
func TestFilterRejectsEmptyIntent(t *testing.T) {
	active := gen.LifecycleIntent("ACTIVE")
	cases := []struct {
		name string
		in   gen.AdminDomainFilter
		ok   bool
	}{
		{"unset", gen.AdminDomainFilter{}, true},
		{"one", gen.AdminDomainFilter{Intent: &[]gen.LifecycleIntent{active}}, true},
		{"empty", gen.AdminDomainFilter{Intent: &[]gen.LifecycleIntent{}}, false},
		{"AND of one", gen.AdminDomainFilter{AND: &[]gen.AdminDomainFilter{{}}}, true},
		{"empty AND", gen.AdminDomainFilter{AND: &[]gen.AdminDomainFilter{}}, false},
		{"empty OR", gen.AdminDomainFilter{OR: &[]gen.AdminDomainFilter{}}, false},
		{"empty NOT", gen.AdminDomainFilter{NOT: &[]gen.AdminDomainFilter{}}, false},
		{"empty intent in a nested filter", gen.AdminDomainFilter{OR: &[]gen.AdminDomainFilter{{Intent: &[]gen.LifecycleIntent{}}}}, false},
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
		{"all", gen.DomainOrderBy{Name: &asc, CreatedAt: &asc, ModifiedAt: &asc}, false},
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
