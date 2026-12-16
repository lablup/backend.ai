package sessiontemplateapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// Reader reads a template with the permission of the acting user.
type Reader interface {
	Get(ctx context.Context, id entity.SessionTemplateID) (sessiontemplate.SessionTemplate, error)
}

// WithTemplates returns the session Ops whose Create reads the template a request names
// (SessionTemplateID) with the READ of the acting user and creates the session from Apply. A
// template the user cannot read, one that does not exist and a deleted one fail the create
// before the session store runs. The other operations are the ones of ops.
func WithTemplates(ops sessionapi.Ops, templates Reader) sessionapi.Ops {
	return fromTemplates{Ops: ops, templates: templates}
}

type fromTemplates struct {
	sessionapi.Ops
	templates Reader
}

// Create creates a session. A request that names a template is filled with the template first.
func (f fromTemplates) Create(ctx context.Context, in session.CreateInput) (session.Session, error) {
	if in.SessionTemplateID != nil {
		t, err := f.templates.Get(ctx, entity.NewID[entity.SessionTemplateKind](*in.SessionTemplateID))
		if err != nil {
			return session.Session{}, err
		}
		if t.State != lifecycle.StateReady {
			return session.Session{}, errcode.NewEntity(session.Type(), errcode.Create, errcode.Conflict).WithMsg("the session template is deleted")
		}
		if in, err = Apply(t, in); err != nil {
			return session.Session{}, err
		}
	}
	return f.Ops.Create(ctx, in)
}
