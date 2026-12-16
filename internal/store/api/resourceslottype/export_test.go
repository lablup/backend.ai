package resourceslottypestore_test

import (
	"github.com/lablup/backend.ai/internal/domain/query"
)

func stringEq(s string) *query.StringFilter { return &query.StringFilter{Equals: &s} }
