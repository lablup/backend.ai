package executionenvironmentstore_test

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type executionenvironmentID = entity.ExecutionEnvironmentID

func stringEq(s string) *query.StringFilter { return &query.StringFilter{Equals: &s} }
