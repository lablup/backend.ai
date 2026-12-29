package entityextstore

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/entityext/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	// Pools is the primary pool, which every write and the load of the states use.
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
	// Registries are the registries of the entity kinds, one for each kind.
	Registries []entityext.Switchable
	// Notifier is told after the commit of a change of a state, so the other API servers
	// reload the states.
	Notifier *wakeup.Notifier
}

// Store reads the enabled states of the entity extensions and changes them. Build it with New.
type Store struct {
	env      pipeline.Env
	gate     *rbacstore.Gate
	q        *sqlgen.Queries
	regs     map[entityext.Kind]entityext.Switchable
	notifier *wakeup.Notifier
}

// New returns the Store. It fails when two registries have the same kind.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("entity extension store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("entity extension store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("entity extension store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("entity extension store: Positions is required")
	case d.Notifier == nil:
		return nil, errors.New("entity extension store: Notifier is required")
	}
	regs := make(map[entityext.Kind]entityext.Switchable, len(d.Registries))
	for _, r := range d.Registries {
		if _, dup := regs[r.Kind()]; dup {
			return nil, fmt.Errorf("entity extension store: two registries of the kind %q", r.Kind())
		}
		regs[r.Kind()] = r
	}
	return &Store{
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		gate:     d.Gate,
		q:        sqlgen.New(),
		regs:     regs,
		notifier: d.Notifier,
	}, nil
}

// Reload reads the states of every kind and applies them to the registries: a system read
// with no request actor, which the app runs at startup and after a notification. A state of
// a kind with no registry is ignored.
func (s *Store) Reload(ctx context.Context) error {
	rows, err := pipeline.ReadPublic(ctx, s.env, statesRead{q: s.q})
	if err != nil {
		return fmt.Errorf("read the entity extension states: %w", err)
	}
	byKind := make(map[entityext.Kind][]entityext.State, len(s.regs))
	for _, r := range rows {
		kind := entityext.Kind(r.Kind)
		byKind[kind] = append(byKind[kind], entityext.State{Name: entityext.Name(r.Name), Enabled: r.Enabled})
	}
	for kind, reg := range s.regs {
		reg.Apply(byKind[kind])
	}
	return nil
}

// statesRead reads the states of every kind, with no request actor.
type statesRead struct{ q *sqlgen.Queries }

func (statesRead) Operation() rbac.Operation { return entityext.ListAllOperation().Operation }

func (statesRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r statesRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]sqlgen.ListEntityExtensionStatesRow, error) {
	return r.q.ListEntityExtensionStates(ctx, tx)
}

// ListsAll reports whether the list of the acting user shows the disabled entity extensions
// too: a superadmin and a monitor do (entityext.ListAllOperation).
func (s *Store) ListsAll(ctx context.Context) (bool, error) {
	return s.gate.Unrestricted(ctx, entityext.ListAllOperation().Operation)
}

// Enable enables an entity extension of the kind. It needs a superadmin. An unknown kind or
// name is NotFound. A request that changes nothing records its audit entry and notifies
// nobody.
func (s *Store) Enable(ctx context.Context, kind entityext.Kind, name entityext.Name) (entityext.State, error) {
	return s.set(ctx, kind, name, true)
}

// Disable disables an entity extension of the kind. It needs a superadmin. An unknown kind or
// name is NotFound, and an entity extension that cannot be disabled is InvalidInput. A request
// that changes nothing records its audit entry and notifies nobody.
func (s *Store) Disable(ctx context.Context, kind entityext.Kind, name entityext.Name) (entityext.State, error) {
	return s.set(ctx, kind, name, false)
}

func (s *Store) set(ctx context.Context, kind entityext.Kind, name entityext.Name, enabled bool) (entityext.State, error) {
	if _, err := entityext.ParseName(string(name)); err != nil {
		return entityext.State{}, err
	}
	op := entityext.DisableOperation()
	if enabled {
		op = entityext.EnableOperation()
	}
	res, err := pipeline.Write(ctx, s.env, switchWrite{s: s, op: op, kind: kind, name: name, enabled: enabled})
	if err != nil {
		return entityext.State{}, err
	}
	// This server applies the change at once; the others get it through the notification.
	if reg, ok := s.regs[kind]; ok {
		reg.Set(name, enabled)
	}
	if res.changed {
		s.notifier.NotifyPayload(string(kind))
	}
	return res.state, nil
}

// switched is the result of a write of a state: the state and whether the row changed.
type switched struct {
	state   entityext.State
	changed bool
}

// switchWrite is the write of one state, a superadmin operation.
type switchWrite struct {
	s       *Store
	op      rbac.SuperadminOp
	kind    entityext.Kind
	name    entityext.Name
	enabled bool
}

func (w switchWrite) Requirement() rbac.Requirement { return rbac.SuperadminRequirement{Op: w.op} }

// maxDetail bounds the name of a request in the audit description: the name is input.
const maxDetail = 140

// dropNUL removes a NUL character, which a text column rejects. strings.Map also turns a
// byte of invalid UTF-8 into U+FFFD, so the detail is valid text.
func dropNUL(r rune) rune {
	if r == 0 {
		return -1
	}
	return r
}

// AuditDetail names the kind and the name in the description of the audit entries, as the
// pair is not an entity id (pipeline.AuditDetailer).
func (w switchWrite) AuditDetail() string {
	d := strings.Map(dropNUL, string(w.kind)+"/"+string(w.name))
	if len(d) > maxDetail {
		d = strings.ToValidUTF8(d[:maxDetail], "")
	}
	return d
}

func (w switchWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (switched, error) {
	reg, ok := w.s.regs[w.kind]
	if !ok {
		return switched{}, errcode.NewSystem(entityext.ErrorDomain, errcode.Update, errcode.NotFound).
			WithMsg(fmt.Sprintf("unknown entity extension kind %q", w.kind))
	}
	if err := reg.CheckSwitch(w.name, w.enabled); err != nil {
		return switched{}, err
	}
	var changed bool
	var err error
	if w.enabled {
		_, changed, err = db.Optional(w.s.q.EnableEntityExtension(ctx, tx, sqlgen.EnableEntityExtensionParams{Kind: string(w.kind), Name: string(w.name)}))
	} else {
		_, changed, err = db.Optional(w.s.q.DisableEntityExtension(ctx, tx, sqlgen.DisableEntityExtensionParams{Kind: string(w.kind), Name: string(w.name)}))
	}
	if err != nil {
		return switched{}, db.TranslateError(err, entityext.EntityType, errcode.Update)
	}
	return switched{state: entityext.State{Name: w.name, Enabled: w.enabled}, changed: changed}, nil
}
