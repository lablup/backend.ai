package ingressgroupstore

import (
	"context"
	"net/netip"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of an ingress group: the row, the node and the global
// scope that owns and governs it. The input is a validated one.
type createSpec struct {
	s  *Store
	in ingressgroup.CreateInput
	// cleared receives the group that lost the default mark.
	cleared *[]entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (ingressgroup.IngressGroup, error) {
	if c.in.IsDefault {
		if err := c.s.clearDefault(ctx, tx, defaultMove{purpose: c.in.Purpose, op: errcode.Create, cleared: c.cleared}); err != nil {
			return ingressgroup.IngressGroup{}, err
		}
	}
	p := sqlgen.CreateIngressGroupParams{
		Name:             c.in.Name,
		Purpose:          string(c.in.Purpose),
		Network:          string(c.in.Network),
		HttpsPorts:       toColumn(c.in.Ports.HTTPS),
		TcpPorts:         toColumn(c.in.Ports.TCP),
		AllowedClientIps: toNetworkColumn(c.in.AllowedClientIPs),
		IsDefault:        c.in.IsDefault,
	}
	if c.in.WildcardDomain != nil {
		p.WildcardDomain = pgtype.Text{String: *c.in.WildcardDomain, Valid: true}
	}
	created, err := c.s.q.CreateIngressGroup(ctx, tx, p)
	if err != nil {
		return ingressgroup.IngressGroup{}, db.TranslateError(err, ingressgroup.Type(), errcode.Create)
	}
	return toGroup(created), nil
}

func (createSpec) Target(v ingressgroup.IngressGroup) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(ingressgroup.IngressGroup) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// defaultMove is the move of the default mark of a purpose in a write.
type defaultMove struct {
	purpose ingressgroup.Purpose
	op      errcode.Operation
	// cleared receives the group that lost the mark.
	cleared *[]entity.RuntimeID
}

// lockDefault makes a concurrent write of a default of the purpose wait for this one to commit,
// and then see its row. A write takes it before the lock of any group.
func (s *Store) lockDefault(ctx context.Context, tx pgx.Tx, m defaultMove) error {
	if err := s.uses.LockDefault(ctx, tx, string(m.purpose)); err != nil {
		return db.TranslateError(err, ingressgroup.Type(), m.op)
	}
	return nil
}

// clearDefault takes the mark from the default of the purpose, under lockDefault.
func (s *Store) clearDefault(ctx context.Context, tx pgx.Tx, m defaultMove) error {
	if err := s.lockDefault(ctx, tx, m); err != nil {
		return err
	}
	ids, err := s.q.ClearDefaultIngressGroup(ctx, tx, string(m.purpose))
	if err != nil {
		return db.TranslateError(err, ingressgroup.Type(), m.op)
	}
	for _, id := range ids {
		*m.cleared = append(*m.cleared, id.Runtime())
	}
	return nil
}

// updateSpec is the row.Updater of the fields a superadmin edits. The input is a validated one.
type updateSpec struct {
	s  *Store
	id ingressgroupid.IngressGroupID
	in ingressgroup.UpdateInput
	// cleared receives the group that lost the default mark.
	cleared *[]entity.RuntimeID
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[ingressgroup.IngressGroup], error) {
	held, found, err := u.lock(ctx, tx)
	if err != nil || !found {
		return row.Updated[ingressgroup.IngressGroup]{}, err
	}
	cur := held.group
	next := u.in.Apply(cur)
	if err := u.check(ctx, tx, change{cur: cur, next: next}); err != nil {
		return row.Updated[ingressgroup.IngressGroup]{}, err
	}
	if next.IsDefault && !cur.IsDefault {
		if err := u.s.clearDefault(ctx, tx, held.move); err != nil {
			return row.Updated[ingressgroup.IngressGroup]{}, err
		}
	}
	updated, err := u.write(ctx, tx, next)
	if err != nil {
		return row.Updated[ingressgroup.IngressGroup]{}, err
	}
	if err := u.pend(ctx, tx, change{cur: cur, next: next}); err != nil {
		return row.Updated[ingressgroup.IngressGroup]{}, err
	}
	return row.Updated[ingressgroup.IngressGroup]{Value: updated, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// locked is the group under its lock and the move of the default mark of the update, whose
// purpose is set when the update makes the group the default.
type locked struct {
	group ingressgroup.IngressGroup
	move  defaultMove
}

// lock reads the group under its lock. An update that makes it the default takes the lock of
// the purpose first, in the order of a create, and then locks the default it replaces with it, in
// the order of their ids. The purpose does not change, so it is read with no lock.
func (u updateSpec) lock(ctx context.Context, tx pgx.Tx) (locked, bool, error) {
	move := defaultMove{op: errcode.Update, cleared: u.cleared}
	if u.in.IsDefault != nil && *u.in.IsDefault {
		got, found, err := db.Optional(u.s.q.GetIngressGroup(ctx, tx, u.id))
		if err != nil || !found {
			return locked{}, false, db.TranslateError(err, ingressgroup.Type(), errcode.Update)
		}
		move.purpose = ingressgroup.Purpose(got.Purpose)
		if err := u.s.lockDefault(ctx, tx, move); err != nil {
			return locked{}, false, err
		}
		groups := sqlgen.LockDefaultMoveGroupsParams{ID: u.id, Purpose: got.Purpose}
		if err := u.s.q.LockDefaultMoveGroups(ctx, tx, groups); err != nil {
			return locked{}, false, db.TranslateError(err, ingressgroup.Type(), errcode.Update)
		}
	}
	got, found, err := db.Optional(u.s.q.LockIngressGroup(ctx, tx, u.id))
	if err != nil || !found {
		return locked{}, false, db.TranslateError(err, ingressgroup.Type(), errcode.Update)
	}
	return locked{group: toGroup(sqlgen.IngressGroup(got)), move: move}, true, nil
}

// change is a group before and after an update.
type change struct {
	cur, next ingressgroup.IngressGroup
}

// check refuses an update the group or its frontends do not allow.
func (u updateSpec) check(ctx context.Context, tx pgx.Tx, c change) error {
	if c.cur.IsDefault && !c.next.IsDefault {
		return ingressgroup.DefaultNotUnset()
	}
	if err := ingressgroup.CheckPortPool(errcode.Update, c.next.Ports); err != nil {
		return err
	}
	used, err := u.portsInUse(ctx, tx, ingressgroup.RemovedPorts(c.cur.Ports, c.next.Ports))
	if err != nil {
		return err
	}
	if used {
		return ingressgroup.PortInUse()
	}
	if len(c.cur.AllowedClientIPs) == 0 || len(c.next.AllowedClientIPs) != 0 {
		return nil
	}
	used, err = u.portsInUse(ctx, tx, c.next.Ports.TCP)
	if err != nil {
		return err
	}
	if used {
		return ingressgroup.ClientIPsRequired()
	}
	return nil
}

func (u updateSpec) portsInUse(ctx context.Context, tx pgx.Tx, ports []int) (bool, error) {
	used, err := u.s.q.IngressGroupPortsInUse(ctx, tx, sqlgen.IngressGroupPortsInUseParams{IngressGroupID: u.id, Ports: toColumn(ports)})
	if err != nil {
		return false, db.TranslateError(err, ingressgroup.Type(), errcode.Update)
	}
	return used, nil
}

func (u updateSpec) write(ctx context.Context, tx pgx.Tx, v ingressgroup.IngressGroup) (ingressgroup.IngressGroup, error) {
	p := sqlgen.UpdateIngressGroupParams{
		ID:               u.id,
		Name:             v.Name,
		Network:          string(v.Network),
		HttpsPorts:       toColumn(v.Ports.HTTPS),
		TcpPorts:         toColumn(v.Ports.TCP),
		AllowedClientIps: toNetworkColumn(v.AllowedClientIPs),
		IsDefault:        v.IsDefault,
	}
	if v.WildcardDomain != nil {
		p.WildcardDomain = pgtype.Text{String: *v.WildcardDomain, Valid: true}
	}
	got, err := u.s.q.UpdateIngressGroup(ctx, tx, p)
	if err != nil {
		return ingressgroup.IngressGroup{}, db.TranslateError(err, ingressgroup.Type(), errcode.Update)
	}
	return toGroup(sqlgen.IngressGroup(got)), nil
}

// pend makes the frontends whose address the update changes wait for the worker: every one for
// a changed domain, those of TCP ports for changed allowed client IPs.
func (u updateSpec) pend(ctx context.Context, tx pgx.Tx, c change) error {
	p := sqlgen.PendIngressGroupFrontendsParams{IngressGroupID: u.id, EveryPort: !sameDomain(c.cur.WildcardDomain, c.next.WildcardDomain)}
	if !ingressgroup.SameClientNetworks(c.cur.AllowedClientIPs, c.next.AllowedClientIPs) {
		p.Ports = toColumn(c.next.Ports.TCP)
	}
	if !p.EveryPort && len(p.Ports) == 0 {
		return nil
	}
	if err := u.s.q.PendIngressGroupFrontends(ctx, tx, p); err != nil {
		return db.TranslateError(err, ingressgroup.Type(), errcode.Update)
	}
	return nil
}

func sameDomain(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// purgeSpec is the row.Purger of an ingress group. The relations to domains and projects go with
// the row by their foreign key.
type purgeSpec struct {
	s  *Store
	id ingressgroupid.IngressGroupID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.s.q.DeleteIngressGroup(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, ingressgroup.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

// Conflicts are read under the lock of the row, so a frontend or an ingress added meanwhile is
// seen or fails on the missing group.
func (p purgeSpec) Conflicts() []row.Conflict {
	return []row.Conflict{isDefault(p), hasFrontends(p), hasIngresses(p)}
}

type isDefault purgeSpec

func (c isDefault) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	got, found, err := db.Optional(c.s.q.GetIngressGroup(ctx, tx, c.id))
	if err != nil {
		return false, db.TranslateError(err, ingressgroup.Type(), errcode.Purge)
	}
	return found && got.IsDefault, nil
}

func (isDefault) Err() error { return ingressgroup.DefaultNotPurged() }

type hasFrontends purgeSpec

func (c hasFrontends) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	ok, err := c.s.q.IngressGroupHasFrontends(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, ingressgroup.Type(), errcode.Purge)
	}
	return ok, nil
}

func (hasFrontends) Err() error { return ingressgroup.FrontendsLeft() }

type hasIngresses purgeSpec

func (c hasIngresses) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	ok, err := c.s.q.IngressGroupHasIngresses(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, ingressgroup.Type(), errcode.Purge)
	}
	return ok, nil
}

func (hasIngresses) Err() error { return ingressgroup.IngressesLeft() }

func toGroup(r sqlgen.IngressGroup) ingressgroup.IngressGroup {
	v := ingressgroup.IngressGroup{
		ID:               r.ID,
		Name:             r.Name,
		Purpose:          ingressgroup.Purpose(r.Purpose),
		Network:          ingressgroup.Network(r.Network),
		Ports:            ingressgroup.PortPool{HTTPS: fromColumn(r.HttpsPorts), TCP: fromColumn(r.TcpPorts)},
		AllowedClientIPs: r.AllowedClientIps,
		IsDefault:        r.IsDefault,
		CreatedAt:        r.CreatedAt.Time,
		UpdatedAt:        r.UpdatedAt.Time,
	}
	if r.WildcardDomain.Valid {
		domain := r.WildcardDomain.String
		v.WildcardDomain = &domain
	}
	return v
}

// toColumn is the value of a port column: an empty array, not NULL, for no port.
func toColumn(ports []int) []int32 {
	out := make([]int32, len(ports))
	for i, p := range ports {
		out[i] = int32(p)
	}
	return out
}

func fromColumn(ports []int32) []int {
	out := make([]int, len(ports))
	for i, p := range ports {
		out[i] = int(p)
	}
	return out
}

// toNetworkColumn is the value of the client network column, which takes no NULL, which a nil
// slice is.
func toNetworkColumn(prefixes []netip.Prefix) []netip.Prefix {
	if prefixes == nil {
		return []netip.Prefix{}
	}
	return prefixes
}
