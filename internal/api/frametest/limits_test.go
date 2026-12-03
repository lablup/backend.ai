package frametest_test

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	gqlgen "github.com/lablup/backend.ai/internal/api/frametest/graphql/gen"
	restgen "github.com/lablup/backend.ai/internal/api/frametest/rest/gen"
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

// The name of a frame is an entity.DomainName. The length limit of the schema, which
// code generation puts in the validate tag, is the limit of its Parse function.
func TestNameLimitEqualsTheGoConstant(t *testing.T) {
	for name, typ := range map[string]reflect.Type{
		"REST":    reflect.TypeFor[restgen.CreateFrameInput](),
		"GraphQL": reflect.TypeFor[gqlgen.CreateFrameInput](),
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
