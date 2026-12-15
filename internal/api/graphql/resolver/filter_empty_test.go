package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
)

// A filter whose AND, OR or NOT is an empty list sets no nested condition, as a filter that
// leaves them out does.
func TestEmptyNestedFilterListsSetNoCondition(t *testing.T) {
	t.Run("definition", func(t *testing.T) {
		f, err := appConfigDefinitionFilter(gen.AdminAppConfigDefinitionFilter{And: []*gen.AdminAppConfigDefinitionFilter{}, Or: []*gen.AdminAppConfigDefinitionFilter{}, Not: []*gen.AdminAppConfigDefinitionFilter{}})
		if err != nil || f.And != nil || f.Or != nil || f.Not != nil {
			t.Fatalf("filter = %+v, %v", f, err)
		}
	})
	t.Run("allow list item", func(t *testing.T) {
		f, err := appConfigAllowListItemFilter(gen.AdminAppConfigAllowListItemFilter{And: []*gen.AdminAppConfigAllowListItemFilter{}, Or: []*gen.AdminAppConfigAllowListItemFilter{}, Not: []*gen.AdminAppConfigAllowListItemFilter{}})
		if err != nil || f.And != nil || f.Or != nil || f.Not != nil {
			t.Fatalf("filter = %+v, %v", f, err)
		}
	})
	t.Run("fragment admin", func(t *testing.T) {
		f, err := appConfigFragmentAdminFilter(gen.AdminAppConfigFragmentFilter{And: []*gen.AdminAppConfigFragmentFilter{}, Or: []*gen.AdminAppConfigFragmentFilter{}, Not: []*gen.AdminAppConfigFragmentFilter{}})
		if err != nil || f.And != nil || f.Or != nil || f.Not != nil {
			t.Fatalf("filter = %+v, %v", f, err)
		}
	})
	t.Run("fragment scoped", func(t *testing.T) {
		f, err := appConfigFragmentScopedFilter(gen.ScopedAppConfigFragmentFilter{And: []*gen.ScopedAppConfigFragmentFilter{}, Or: []*gen.ScopedAppConfigFragmentFilter{}, Not: []*gen.ScopedAppConfigFragmentFilter{}})
		if err != nil || f.And != nil || f.Or != nil || f.Not != nil {
			t.Fatalf("filter = %+v, %v", f, err)
		}
	})
	t.Run("error log admin", func(t *testing.T) {
		f, err := errorLogAdminFilter(gen.AdminErrorLogFilter{And: []*gen.AdminErrorLogFilter{}, Or: []*gen.AdminErrorLogFilter{}, Not: []*gen.AdminErrorLogFilter{}})
		if err != nil || f.And != nil || f.Or != nil || f.Not != nil {
			t.Fatalf("filter = %+v, %v", f, err)
		}
	})
	t.Run("error log scoped", func(t *testing.T) {
		f, err := errorLogScopedFilter(gen.ScopedErrorLogFilter{And: []*gen.ScopedErrorLogFilter{}, Or: []*gen.ScopedErrorLogFilter{}, Not: []*gen.ScopedErrorLogFilter{}})
		if err != nil || f.And != nil || f.Or != nil || f.Not != nil {
			t.Fatalf("filter = %+v, %v", f, err)
		}
	})
}
