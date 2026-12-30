package environment

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// AppRouter sends the start and stop of an app to the runtime of an execution environment. It
// takes no slot of Options.Concurrency: a runtime limits these calls itself, so that an app that
// does not answer does not keep a kernel from being created. Build it with NewAppRouter.
type AppRouter struct {
	reg *Registry
}

// NewAppRouter returns the router on reg.
func NewAppRouter(reg *Registry) *AppRouter { return &AppRouter{reg: reg} }

// StartApp starts the app in the environment env, the default one for nil.
func (a *AppRouter) StartApp(ctx context.Context, env *entity.ExecutionEnvironmentID, r session.AppStartRequest) (session.AppReply, error) {
	e, err := a.reg.target(env)
	if err != nil {
		return session.AppReply{}, err
	}
	return e.env.Kernels().StartApp(ctx, r)
}

// StopApp stops the app in the environment env, the default one for nil.
func (a *AppRouter) StopApp(ctx context.Context, env *entity.ExecutionEnvironmentID, t session.AppTarget) (session.AppReply, error) {
	e, err := a.reg.target(env)
	if err != nil {
		return session.AppReply{}, err
	}
	return e.env.Kernels().StopApp(ctx, t)
}
