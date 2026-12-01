package app

import (
	_ "github.com/lablup/backend.ai/internal/manager/other" // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres/reconcile/user"
	_ "github.com/lablup/backend.ai/internal/store/postgres/service/user" // want:depguard
)
