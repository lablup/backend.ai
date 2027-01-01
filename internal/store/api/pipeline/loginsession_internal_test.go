package pipeline

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
)

// The gate step refuses every method but a login session before it decides anything.
func TestTheGateRefusesARequestWithoutALoginSession(t *testing.T) {
	user := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	req := rbac.SingleRequirement{Op: rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.UserKind{}.Type(), Permission: rbac.PermissionUpdate, CodeOperation: errcode.Read,
	}}, ID: user.ID.Runtime()}
	for _, method := range []requestctx.AuthMethod{
		requestctx.AuthMethodUnknown, requestctx.AuthMethodPersonalToken, requestctx.AuthMethodCLIToken,
		requestctx.AuthMethodAppAccessToken, requestctx.AuthMethodAppCookie, "a method added later",
	} {
		actor := requestctx.UserActor(user, user)
		actor.Method = method
		c := &call{}
		err := gateStep{req: req, session: true}.around(requestctx.WithActor(context.Background(), actor), c, nil)
		if !errors.Is(err, errcode.Forbidden) || c.result != audit.Refused {
			t.Errorf("%q: err = %v, result = %d", method, err, c.result)
		}
	}
}
