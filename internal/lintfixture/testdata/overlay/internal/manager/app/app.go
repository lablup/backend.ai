package app

import (
	_ "github.com/lablup/backend.ai/internal/assembly/user"
	_ "github.com/lablup/backend.ai/internal/store/postgres/reconcile/user" // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres/service/user"
	_ "github.com/lablup/backend.ai/internal/worker/other" // want:depguard
)
