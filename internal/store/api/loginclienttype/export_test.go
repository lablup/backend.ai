package loginclienttypestore_test

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type loginclienttypeID = entity.LoginClientTypeID

func stringEq(s string) *query.StringFilter { return &query.StringFilter{Equals: &s} }
