package ingressgatewaygroupstore

import (
	"context"
	"net/netip"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgatewaygroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of an ingress gateway group: the row, the node and the global
// scope that owns and governs it. The input is a validated one.
type createSpec struct {
	s  *Store
	in ingressgatewaygroup.CreateInput
	// cleared receives the group that lost the default mark.
	cleared *[]entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (ingressgatewaygroup.IngressGatewayGroup, error) {
	if c.in.IsDefault {
		if err := c.s.clearDefault(ctx, tx, defaultMove{purpose: c.in.Purpose, op: errcode.Create, cleared: c.cleared}); err != nil {
			return ingressgatewaygroup.IngressGatewayGroup{}, err
		}
	}
	p := sqlgen.CreateIngressGatewayGroupParams{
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
	created, err := c.s.q.CreateIngressGatewayGroup(ctx, tx, p)
	if err != nil {
		return ingressgatewaygroup.IngressGatewayGroup{}, db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Create)
	}
	return toGroup(created), nil
}

func (createSpec) Target(v ingressgatewaygroup.IngressGatewayGroup) entity.RuntimeID {
	return v.ID.Runtime()
}

func (c createSpec) CreatedIn(ingressgatewaygroup.IngressGatewayGroup) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// defaultMove is the move of the default mark of a purpose in a write.
type defaultMove struct {
	purpose ingressgatewaygroup.Purpose
	op      errcode.Operation
	// cleared receives the group that lost the mark.
	cleared *[]entity.RuntimeID
}

// lockDefault makes a concurrent write of a default of the purpose wait for this one to commit,
// and then see its row. A write takes it before the lock of any group.
func (s *Store) lockDefault(ctx context.Context, tx pgx.Tx, m defaultMove) error {
	if err := s.uses.LockDefault(ctx, tx, string(m.purpose)); err != nil {
		return db.TranslateError(err, ingressgatewaygroup.Type(), m.op)
	}
	return nil
}

// clearDefault takes the mark from the default of the purpose, under lockDefault.
func (s *Store) clearDefault(ctx context.Context, tx pgx.Tx, m defaultMove) error {
	if err := s.lockDefault(ctx, tx, m); err != nil {
		return err
	}
	ids, err := s.q.ClearDefaultIngressGatewayGroup(ctx, tx, string(m.purpose))
	if err != nil {
		return db.TranslateError(err, ingressgatewaygroup.Type(), m.op)
	}
	for _, id := range ids {
		*m.cleared = append(*m.cleared, id.Runtime())
	}
	return nil
}

// updateSpec is the row.Updater of the fields a superadmin edits. The input is a validated one.
type updateSpec struct {
	s  *Store
	id ingressgatewaygroupid.IngressGatewayGroupID
	in ingressgatewaygroup.UpdateInput
	// cleared receives the group that lost the default mark.
	cleared *[]entity.RuntimeID
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[ingressgatewaygroup.IngressGatewayGroup], error) {
	held, found, err := u.lock(ctx, tx)
	if err != nil || !found {
		return row.Updated[ingressgatewaygroup.IngressGatewayGroup]{}, err
	}
	cur := held.group
	next := u.in.Apply(cur)
	if err := u.check(ctx, tx, change{cur: cur, next: next}); err != nil {
		return row.Updated[ingressgatewaygroup.IngressGatewayGroup]{}, err
	}
	if next.IsDefault && !cur.IsDefault {
		if err := u.s.clearDefault(ctx, tx, held.move); err != nil {
			return row.Updated[ingressgatewaygroup.IngressGatewayGroup]{}, err
		}
	}
	updated, err := u.write(ctx, tx, next)
	if err != nil {
		return row.Updated[ingressgatewaygroup.IngressGatewayGroup]{}, err
	}
	if err := u.pend(ctx, tx, change{cur: cur, next: next}); err != nil {
		return row.Updated[ingressgatewaygroup.IngressGatewayGroup]{}, err
	}
	return row.Updated[ingressgatewaygroup.IngressGatewayGroup]{Value: updated, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// locked is the group under its lock and the move of the default mark of the update, whose
// purpose is set when the update makes the group the default.
type locked struct {
	group ingressgatewaygroup.IngressGatewayGroup
	move  defaultMove
}

// lock reads the group under its lock. An update that makes it the default takes the lock of
// the purpose first, in the order of a create, and then locks the default it replaces with it, in
// the order of their ids. The purpose does not change, so it is read with no lock.
func (u updateSpec) lock(ctx context.Context, tx pgx.Tx) (locked, bool, error) {
	move := defaultMove{op: errcode.Update, cleared: u.cleared}
	if u.in.IsDefault != nil && *u.in.IsDefault {
		got, found, err := db.Optional(u.s.q.GetIngressGatewayGroup(ctx, tx, u.id))
		if err != nil || !found {
			return locked{}, false, db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Update)
		}
		move.purpose = ingressgatewaygroup.Purpose(got.Purpose)
		if err := u.s.lockDefault(ctx, tx, move); err != nil {
			return locked{}, false, err
		}
		groups := sqlgen.LockDefaultMoveGroupsParams{ID: u.id, Purpose: got.Purpose}
		if err := u.s.q.LockDefaultMoveGroups(ctx, tx, groups); err != nil {
			return locked{}, false, db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Update)
		}
	}
	got, found, err := db.Optional(u.s.q.LockIngressGatewayGroup(ctx, tx, u.id))
	if err != nil || !found {
		return locked{}, false, db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Update)
	}
	return locked{group: toGroup(sqlgen.IngressGatewayGroup(got)), move: move}, true, nil
}

// change is a group before and after an update.
type change struct {
	cur, next ingressgatewaygroup.IngressGatewayGroup
}

// check refuses an update the group or its frontends do not allow.
func (u updateSpec) check(ctx context.Context, tx pgx.Tx, c change) error {
	if c.cur.IsDefault && !c.next.IsDefault {
		return ingressgatewaygroup.DefaultNotUnset()
	}
	if err := ingressgatewaygroup.CheckPortPool(errcode.Update, c.next.Ports); err != nil {
		return err
	}
	used, err := u.portsInUse(ctx, tx, ingressgatewaygroup.RemovedPorts(c.cur.Ports, c.next.Ports))
	if err != nil {
		return err
	}
	if used {
		return ingressgatewaygroup.PortInUse()
	}
	if len(c.cur.AllowedClientIPs) == 0 || len(c.next.AllowedClientIPs) != 0 {
		return nil
	}
	used, err = u.portsInUse(ctx, tx, c.next.Ports.TCP)
	if err != nil {
		return err
	}
	if used {
		return ingressgatewaygroup.ClientIPsRequired()
	}
	return nil
}

func (u updateSpec) portsInUse(ctx context.Context, tx pgx.Tx, ports []int) (bool, error) {
	used, err := u.s.q.IngressGatewayGroupPortsInUse(ctx, tx, sqlgen.IngressGatewayGroupPortsInUseParams{IngressGatewayGroupID: u.id, Ports: toColumn(ports)})
	if err != nil {
		return false, db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Update)
	}
	return used, nil
}

func (u updateSpec) write(ctx context.Context, tx pgx.Tx, v ingressgatewaygroup.IngressGatewayGroup) (ingressgatewaygroup.IngressGatewayGroup, error) {
	p := sqlgen.UpdateIngressGatewayGroupParams{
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
	got, err := u.s.q.UpdateIngressGatewayGroup(ctx, tx, p)
	if err != nil {
		return ingressgatewaygroup.IngressGatewayGroup{}, db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Update)
	}
	return toGroup(sqlgen.IngressGatewayGroup(got)), nil
}

// pend makes the frontends whose address the update changes wait for the worker: every one for
// a changed domain, those of TCP ports for changed allowed client IPs.
func (u updateSpec) pend(ctx context.Context, tx pgx.Tx, c change) error {
	p := sqlgen.PendIngressGatewayGroupFrontendsParams{IngressGatewayGroupID: u.id, EveryPort: !sameDomain(c.cur.WildcardDomain, c.next.WildcardDomain)}
	if !ingressgatewaygroup.SameClientNetworks(c.cur.AllowedClientIPs, c.next.AllowedClientIPs) {
		p.Ports = toColumn(c.next.Ports.TCP)
	}
	if !p.EveryPort && len(p.Ports) == 0 {
		return nil
	}
	if err := u.s.q.PendIngressGatewayGroupFrontends(ctx, tx, p); err != nil {
		return db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Update)
	}
	return nil
}

func sameDomain(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// purgeSpec is the row.Purger of an ingress gateway group. The relations to domains and projects go with
// the row by their foreign key.
type purgeSpec struct {
	s  *Store
	id ingressgatewaygroupid.IngressGatewayGroupID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.s.q.DeleteIngressGatewayGroup(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

// Conflicts are read under the lock of the row, so a frontend, an ingress gateway or a preset item
// added meanwhile is seen or fails on the missing group.
func (p purgeSpec) Conflicts() []row.Conflict {
	return []row.Conflict{isDefault(p), hasFrontends(p), hasIngressGateways(p), hasPresets(p)}
}

type isDefault purgeSpec

func (c isDefault) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	got, found, err := db.Optional(c.s.q.GetIngressGatewayGroup(ctx, tx, c.id))
	if err != nil {
		return false, db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Purge)
	}
	return found && got.IsDefault, nil
}

func (isDefault) Err() error { return ingressgatewaygroup.DefaultNotPurged() }

type hasFrontends purgeSpec

func (c hasFrontends) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	ok, err := c.s.q.IngressGatewayGroupHasFrontends(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Purge)
	}
	return ok, nil
}

func (hasFrontends) Err() error { return ingressgatewaygroup.FrontendsLeft() }

type hasIngressGateways purgeSpec

func (c hasIngressGateways) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	ok, err := c.s.q.IngressGatewayGroupHasIngressGateways(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Purge)
	}
	return ok, nil
}

func (hasIngressGateways) Err() error { return ingressgatewaygroup.IngressGatewaysLeft() }

type hasPresets purgeSpec

func (c hasPresets) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	ok, err := c.s.q.IngressGatewayGroupHasPresets(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, ingressgatewaygroup.Type(), errcode.Purge)
	}
	return ok, nil
}

func (hasPresets) Err() error { return ingressgatewaygroup.PresetsLeft() }

func toGroup(r sqlgen.IngressGatewayGroup) ingressgatewaygroup.IngressGatewayGroup {
	v := ingressgatewaygroup.IngressGatewayGroup{
		ID:               r.ID,
		Name:             r.Name,
		Purpose:          ingressgatewaygroup.Purpose(r.Purpose),
		Network:          ingressgatewaygroup.Network(r.Network),
		Ports:            ingressgatewaygroup.PortPool{HTTPS: fromColumn(r.HttpsPorts), TCP: fromColumn(r.TcpPorts)},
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
