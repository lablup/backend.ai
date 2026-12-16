package loginhistorystore

import (
	"context"
	"net/netip"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginhistory"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func (s *Store) searchQuery(in loginhistory.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: columns(), Skip: in.Skip}, nil
}

// GlobalSearch reads one page of the history of every user by offset, with the total. The gate
// is the global READ of the history.
func (s *Store) GlobalSearch(ctx context.Context, in loginhistory.SearchInput) (query.Result[loginhistory.LoginHistory], error) {
	return pipeline.Read(ctx, s.env, offsetRead{s: s, in: in})
}

// ScopedSearch reads one page of the history of the users of in.UserIDs by offset. The gate is
// the READ of each user, which the global READ of the history passes as well.
func (s *Store) ScopedSearch(ctx context.Context, in loginhistory.ScopedSearchInput) (query.Result[loginhistory.LoginHistory], error) {
	if err := in.Validate(); err != nil {
		return query.Result[loginhistory.LoginHistory]{}, err
	}
	return pipeline.Read(ctx, s.env, offsetRead{s: s, in: in.SearchInput, owners: in.UserIDs})
}

// MySearch reads one page of the history of the acting user.
func (s *Store) MySearch(ctx context.Context, in loginhistory.SearchInput) (query.Result[loginhistory.LoginHistory], error) {
	u, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[loginhistory.LoginHistory]{}, errcode.NewEntity(loginhistory.Type(), errcode.Search, errcode.Unauthorized).WithMsg("no acting user")
	}
	return s.ScopedSearch(ctx, loginhistory.ScopedSearchInput{UserIDs: []entity.UserID{u.ID}, SearchInput: in})
}

// offsetRead is the read of GlobalSearch, and of ScopedSearch when owners is set.
type offsetRead struct {
	s      *Store
	in     loginhistory.SearchInput
	owners []entity.UserID
}

func (r offsetRead) Requirement() rbac.Requirement {
	if r.owners == nil {
		return rbac.GlobalRequirement{Op: loginhistory.SearchOperation()}
	}
	req := rbac.FieldRequirement{Global: loginhistory.SearchOperation()}
	for _, o := range r.owners {
		req.Owners = append(req.Owners, rbac.SingleRequirement{Op: loginhistory.ScopedSearchOperation(), ID: o.Runtime()})
	}
	return req
}

func (offsetRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r offsetRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[loginhistory.LoginHistory], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[loginhistory.LoginHistory]{}, err
	}
	var res query.Result[loginhistory.LoginHistory]
	if r.owners == nil {
		res, err = r.s.searcher.Global(ctx, tx, q)
	} else {
		scopes := make([]entity.RuntimeID, len(r.owners))
		for i, o := range r.owners {
			scopes[i] = o.Runtime()
		}
		res, err = r.s.searcher.Scoped(ctx, tx, scopes, q)
	}
	if err != nil {
		return res, err
	}
	return res, r.s.maskAddresses(ctx, tx, res.Items)
}

// GlobalCursorSearch reads the history of every user after a cursor, newest first. The gate is
// the global READ of the history. A row within the settle window is left out.
func (s *Store) GlobalCursorSearch(ctx context.Context, in loginhistory.CursorSearchInput) (loginhistory.CursorPage, error) {
	return pipeline.Read(ctx, s.env, cursorRead{s: s, in: in})
}

type cursorRead struct {
	s  *Store
	in loginhistory.CursorSearchInput
}

func (cursorRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: loginhistory.SearchOperation()}
}

func (cursorRead) ReadTarget() db.ReadTarget { return db.ReadStandbyPermissionOnly }

func (r cursorRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (loginhistory.CursorPage, error) {
	q := search.CursorQuery{Where: filterCond(r.in.Filter), Limit: r.in.Limit, Columns: columns(), Skip: r.in.Skip}
	if r.in.After != nil {
		c, err := r.s.spec.ParseCursor(*r.in.After)
		if err != nil {
			return loginhistory.CursorPage{}, err
		}
		q.After = &c
	}
	res, err := r.s.searcher.GlobalCursor(ctx, tx, q)
	if err != nil {
		return loginhistory.CursorPage{}, err
	}
	if err := r.s.maskAddresses(ctx, tx, res.Items); err != nil {
		return loginhistory.CursorPage{}, err
	}
	page := loginhistory.CursorPage{Items: make([]loginhistory.Item, len(res.Cursors)), HasNext: res.HasNext}
	for i, c := range res.Cursors {
		page.Items[i].Cursor = c.String()
		if i < len(res.Items) {
			page.Items[i].History = res.Items[i]
		}
	}
	return page, nil
}

// maskAddresses applies the client IP masking policy of the login history, else the default
// one, to the address of each row: a row the policy drops has none. The policy is read in the
// transaction of the read, so a change of the policy applies to the rows already stored.
func (s *Store) maskAddresses(ctx context.Context, tx pgx.Tx, rows []loginhistory.LoginHistory) error {
	if len(rows) == 0 {
		return nil
	}
	got, err := s.q.ListLoginHistoryMaskingPolicies(ctx, tx)
	if err != nil {
		return db.TranslateSearchError(err, loginhistory.Type())
	}
	policies := make([]clientipmasking.Policy, len(got))
	for i, r := range got {
		policies[i] = clientipmasking.Policy{TargetType: clientipmasking.Target(r.TargetType), Mode: clientipmasking.Mode(r.Mode)}
		if r.Ipv4Prefix.Valid {
			n := int(r.Ipv4Prefix.Int16)
			policies[i].IPv4Prefix = &n
		}
		if r.Ipv6Prefix.Valid {
			n := int(r.Ipv6Prefix.Int16)
			policies[i].IPv6Prefix = &n
		}
	}
	policy := clientipmasking.Resolve(policies, clientipmasking.TargetLoginHistory)
	if policy == nil {
		return nil
	}
	for i := range rows {
		if rows[i].ClientIP == nil {
			continue
		}
		addr, err := netip.ParseAddr(*rows[i].ClientIP)
		if err != nil {
			rows[i].ClientIP = nil
			continue
		}
		masked, ok := clientipmasking.Mask(policy, addr)
		if !ok {
			rows[i].ClientIP = nil
			continue
		}
		v := masked.String()
		rows[i].ClientIP = &v
	}
	return nil
}

// GlobalAggregate counts the rows of the whole table that match the filter, in total and for
// each group. The gate is the global READ of the history. One statement reads the total and
// the groups.
func (s *Store) GlobalAggregate(ctx context.Context, in loginhistory.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.env, aggregateRead{s: s, in: in})
}

type aggregateRead struct {
	s  *Store
	in loginhistory.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: loginhistory.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	groups, err := aggregateGroups(r.in.GroupBy)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(r.in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{Where: filterCond(r.in.Filter), Groups: groups, Order: order, Limit: r.in.Limit})
}

func invalid(msg string) error {
	return errcode.NewEntity(loginhistory.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// aggregateGroups maps the group fields of a request to the columns. A time field needs an
// interval and a time zone, and any other field takes neither.
func aggregateGroups(in []query.Group[loginhistory.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Field.IsTime() != (g.Interval != nil) || g.Field.IsTime() != (g.Timezone != nil) {
			return nil, invalid("a time group takes an interval and a time zone, and any other group takes neither")
		}
		for _, earlier := range in[:i] {
			if earlier.Field == g.Field {
				return nil, invalid("a group field is given twice")
			}
		}
		switch g.Field {
		case loginhistory.GroupResult:
			out[i] = search.TextGroup(schema.LoginHistoryResult)
		case loginhistory.GroupDomainID:
			out[i] = search.IDGroup(schema.LoginHistoryDomainID)
		case loginhistory.GroupUserID:
			out[i] = search.IDGroup(schema.LoginHistoryUserID)
		case loginhistory.GroupCreatedAt:
			out[i] = search.TimeGroup(schema.LoginHistoryCreatedAt, *g.Interval, *g.Timezone)
		default:
			return nil, invalid("unknown group field")
		}
	}
	return out, nil
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key
// part needs its field in the group list.
func aggregateOrder(in loginhistory.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction, By: query.ByKey}
		var field loginhistory.GroupField
		switch o.Field {
		case loginhistory.PartCount:
			ao.By = query.ByCount
		case loginhistory.PartResult:
			field = loginhistory.GroupResult
		case loginhistory.PartDomainID:
			field = loginhistory.GroupDomainID
		case loginhistory.PartUserID:
			field = loginhistory.GroupUserID
		case loginhistory.PartCreatedAt:
			field = loginhistory.GroupCreatedAt
		default:
			return nil, invalid("unknown order part")
		}
		if ao.By == query.ByKey {
			idx := -1
			for j, g := range in.GroupBy {
				if g.Field == field {
					idx = j
				}
			}
			if idx < 0 {
				return nil, invalid("an order by a group key needs the field in groupBy")
			}
			ao.Index = idx
		}
		out[i] = ao
	}
	return out, nil
}
