package pipeline

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/pipeline/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// MembershipChange is a change of the members of a project: what it asks the gate and the
// members the entity store admits.
type MembershipChange interface {
	Membership() rbac.MembershipRequirement
	// Admit runs after the gate in the transaction of the change and returns the members
	// of the requirement the change applies to. An error refuses the change and is a
	// failure. The store refuses what the project does not take (a project that is not
	// there, a join to a personal project, a leave from a model-store project) and leaves
	// out a member the project cannot take (a user outside the domain of the project).
	Admit(ctx context.Context, tx pgx.Tx) ([]entity.UserID, error)
}

// Join puts the members on the project as one write: caller, guard, position, tx, audit,
// gate, admit, body. Each admitted member the project does not reach yet gets a share of
// the project capped to READ, the active auto_assign roles of the project and the role of
// the requirement. A member already reached is left as it stands. It returns the members
// that joined. A role that is not an active role of the project is NotFound. No member
// returns nothing after the gate, without Admit.
func Join(ctx context.Context, env Env, m MembershipChange) ([]entity.UserID, error) {
	return changeMembers(ctx, env, m, true)
}

// Leave takes the admitted members off the project as one write: the project stops
// holding each one, and every role of the project each one holds is taken back, whether
// the member was on the project or not. It returns the members that were on the project.
func Leave(ctx context.Context, env Env, m MembershipChange) ([]entity.UserID, error) {
	return changeMembers(ctx, env, m, false)
}

func changeMembers(ctx context.Context, env Env, m MembershipChange, join bool) ([]entity.UserID, error) {
	req := m.Membership()
	req.Members = uniqueUsers(req.Members)
	members := make([]entity.RuntimeID, len(req.Members))
	for i, u := range req.Members {
		members[i] = u.Runtime()
	}
	c := &call{env: env, op: req.Operation(), kind: audit.KindMembership, targets: members, scopes: []entity.RuntimeID{req.Project.Runtime()}}
	body := &membershipBody{change: m, req: req, join: join}
	steps := chain{writeCaller{}, guard{err: validateMembership(req, join)}, position{}, writeTx{}, auditStep{}, membershipGate{req: req}, body}
	if err := steps.run(ctx, c); err != nil {
		return nil, err
	}
	if c.failed != nil {
		return nil, c.failed
	}
	return body.changed, nil
}

// validateMembership rejects, before the transaction, an operation on another entity type
// than user and a role on a leave.
func validateMembership(req rbac.MembershipRequirement, join bool) error {
	switch {
	case req.Op.EntityType != (entity.UserKind{}).Type():
		return invalidInput(req.Op.Operation, "a membership operation is on the user entity type")
	case !join && req.Role != nil:
		return invalidInput(req.Op.Operation, "a leave grants no role")
	}
	return nil
}

// membershipGate decides the project.
type membershipGate struct {
	req rbac.MembershipRequirement
}

func (s membershipGate) around(ctx context.Context, c *call, next chain) error {
	if err := c.env.Gate.Membership(ctx, c.tx, s.req.Op, s.req.Project); err != nil {
		c.result = resultOfGate(err)
		return err
	}
	return next.run(ctx, c)
}

// membershipBody asks the entity store for the admitted members, then writes them.
type membershipBody struct {
	change  MembershipChange
	req     rbac.MembershipRequirement
	join    bool
	changed []entity.UserID
}

func (s *membershipBody) around(ctx context.Context, c *call, next chain) error {
	if s.join && len(s.req.Members) == 0 {
		return next.run(ctx, c)
	}
	admitted, err := s.change.Admit(ctx, c.tx)
	if err != nil {
		return err
	}
	w := membershipWrite{q: sqlgen.New(), g: graph.New(), tx: c.tx, req: s.req, admitted: s.named(admitted)}
	if s.join {
		s.changed, err = w.join(ctx)
	} else {
		s.changed, err = w.leave(ctx)
	}
	if err != nil {
		return err
	}
	return next.run(ctx, c)
}

// named returns the admitted members that the requirement names, in its order.
func (s *membershipBody) named(admitted []entity.UserID) []entity.UserID {
	out := make([]entity.UserID, 0, len(admitted))
	for _, u := range s.req.Members {
		if slices.Contains(admitted, u) {
			out = append(out, u)
		}
	}
	return out
}

// membershipWrite is the writes of one change of members in its transaction.
type membershipWrite struct {
	q        *sqlgen.Queries
	g        *graph.Writer
	tx       pgx.Tx
	req      rbac.MembershipRequirement
	admitted []entity.UserID
}

func (w membershipWrite) join(ctx context.Context) ([]entity.UserID, error) {
	if w.req.Role != nil {
		if err := w.checkRole(ctx); err != nil {
			return nil, err
		}
	}
	reached, err := w.reached(ctx)
	if err != nil {
		return nil, err
	}
	var joining []entity.UserID
	for _, u := range w.admitted {
		if !slices.Contains(reached, u.UUID()) {
			joining = append(joining, u)
		}
	}
	if len(joining) == 0 {
		return nil, nil
	}
	project := w.req.Project.Runtime()
	if err := w.g.ProvisionGlobal(ctx, w.tx, project); err != nil {
		return nil, err
	}
	for _, u := range joining {
		if err := w.g.ResetShare(ctx, w.tx, graph.Link{Scope: project, Entity: u.Runtime()}, rbac.PermissionRead); err != nil {
			return nil, err
		}
	}
	ids := uuidsOf(joining)
	if err := w.q.GrantAutoAssignRoles(ctx, w.tx, sqlgen.GrantAutoAssignRolesParams{UserIds: ids, ScopeType: string(w.req.Project.Runtime().Type), ScopeID: w.req.Project.UUID()}); err != nil {
		return nil, w.translate(err)
	}
	if w.req.Role != nil {
		if err := w.q.GrantRole(ctx, w.tx, sqlgen.GrantRoleParams{RoleID: w.req.Role.UUID(), UserIds: ids}); err != nil {
			return nil, w.translate(err)
		}
	}
	return joining, nil
}

func (w membershipWrite) leave(ctx context.Context) ([]entity.UserID, error) {
	if len(w.admitted) == 0 {
		return nil, nil
	}
	reached, err := w.reached(ctx)
	if err != nil {
		return nil, err
	}
	project := w.req.Project.Runtime()
	var left []entity.UserID
	for _, u := range w.admitted {
		if err := w.g.Disown(ctx, w.tx, graph.Link{Scope: project, Entity: u.Runtime()}); err != nil {
			return nil, err
		}
		if slices.Contains(reached, u.UUID()) {
			left = append(left, u)
		}
	}
	err = w.q.RevokeScopeRoles(ctx, w.tx, sqlgen.RevokeScopeRolesParams{UserIds: uuidsOf(w.admitted), ScopeType: string(w.req.Project.Runtime().Type), ScopeID: w.req.Project.UUID()})
	if err != nil {
		return nil, w.translate(err)
	}
	return left, nil
}

// reached returns the admitted members the project reaches.
func (w membershipWrite) reached(ctx context.Context) ([]uuid.UUID, error) {
	members := make([]entity.RuntimeID, len(w.admitted))
	for i, u := range w.admitted {
		members[i] = u.Runtime()
	}
	return w.g.Reached(ctx, w.tx, w.req.Project.Runtime(), members)
}

// checkRole refuses a role that is not an active role of the project. A role that is not
// there and one of another scope answer alike.
func (w membershipWrite) checkRole(ctx context.Context) error {
	active, err := w.q.SelectActiveProjectRole(ctx, w.tx, sqlgen.SelectActiveProjectRoleParams{RoleID: *w.req.Role, ProjectID: w.req.Project.UUID()})
	if err != nil {
		return w.translate(err)
	}
	if !active {
		return errcode.NewEntity(entity.RoleKind{}.Type(), w.req.Op.CodeOperation, errcode.NotFound).
			WithMsg("the role is not an active role of the project")
	}
	return nil
}

func (w membershipWrite) translate(err error) error {
	return db.TranslateError(err, w.req.Op.EntityType, w.req.Op.CodeOperation)
}

func uuidsOf(ids []entity.UserID) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

// uniqueUsers returns ids without repeats, in the order of their first position.
func uniqueUsers(ids []entity.UserID) []entity.UserID {
	out := make([]entity.UserID, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
