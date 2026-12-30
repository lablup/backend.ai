package ingressfrontend

// The deletion of the access logins that can no longer be used (BEP-1092).

import (
	"time"

	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
)

// LoginSweep is one batch of the deletion of the access logins of ended login sessions. A login
// session has ended when it was revoked or invalidated, when it expired by ExpiredBy, or when its
// last use is IdleBefore or earlier.
type LoginSweep struct {
	ExpiredBy, IdleBefore time.Time
	// After is the last login of the batch before, the zero ID for the first batch.
	After ingressfrontendid.AccessLoginID
	Limit int
}

// SweptLogins is what a batch of a LoginSweep read and deleted.
type SweptLogins struct {
	Read, Deleted int
	// Last is the last login read, that of LoginSweep.After when none was.
	Last ingressfrontendid.AccessLoginID
}
