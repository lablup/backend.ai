package metricpresetcategorystore_test

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type metricpresetcategoryID = entity.MetricPresetCategoryID

func stringEq(s string) *query.StringFilter { return &query.StringFilter{Equals: &s} }
