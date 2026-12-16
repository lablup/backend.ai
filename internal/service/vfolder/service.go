package vfolderservice

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// Store is what the service asks the database. The store of the vfolder implements it.
type Store interface {
	// FileTarget decides the grant on the vfolder for the acting user and returns where its
	// files are. It makes no external call and records no audit entry.
	FileTarget(ctx context.Context, id entity.VFolderID, grant vfolder.FileGrant) (vfolder.FileTarget, error)
}

// Deps are the objects the service calls.
type Deps struct {
	Store Store
	// Proxies is the registry of the Storage Proxies. Nil issues no token.
	Proxies *Registry
	// Now is the clock. Nil is time.Now.
	Now func() time.Time
}

// Service issues file tokens. Build it with New.
type Service struct {
	store   Store
	proxies *Registry
	now     func() time.Time
}

// New returns the Service.
func New(d Deps) (*Service, error) {
	if d.Store == nil {
		return nil, errors.New("vfolder file token service: Store is required")
	}
	now := d.Now
	if now == nil {
		now = time.Now
	}
	return &Service{store: d.Store, proxies: d.Proxies, now: now}, nil
}

// Issue signs a file token for the grant of the input on the vfolder. The acting user needs the
// READ of the vfolder for an operation that reads and the UPDATE for one that changes files, and
// the storage policy of the volume must allow the operation. A
// server with no Storage Proxy configured is not implemented; a volume no proxy serves is an
// internal error.
func (s *Service) Issue(ctx context.Context, id entity.VFolderID, in vfolder.FileTokenInput) (vfolder.FileToken, error) {
	code := vfolder.IssueFileTokenReadOperation().CodeOperation
	grant, err := in.Validate()
	if err != nil {
		return vfolder.FileToken{}, err
	}
	if s.proxies.Empty() {
		return vfolder.FileToken{}, errcode.NewEntity(vfolder.Type(), code, errcode.NotImplemented).WithMsg("no Storage Proxy is configured")
	}
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return vfolder.FileToken{}, errcode.NewEntity(vfolder.Type(), code, errcode.Unauthorized)
	}
	target, err := s.store.FileTarget(ctx, id, grant)
	if err != nil {
		return vfolder.FileToken{}, err
	}
	p, ok := s.proxies.of(target.VolumeName)
	if !ok {
		slog.ErrorContext(ctx, "no storage proxy serves the volume", "volume", target.VolumeName)
		return vfolder.FileToken{}, errcode.NewEntity(vfolder.Type(), code, errcode.Internal).WithMsg("no Storage Proxy serves the volume of the vfolder")
	}
	now := s.now().Truncate(time.Second)
	exp := now.Add(grant.TTL())
	ops := make([]string, len(grant.Operations))
	for i, o := range grant.Operations {
		ops[i] = string(o)
	}
	tok, err := sign(p.activeKID, p.keys[p.activeKID], Claims{
		Aud: p.name, Sub: user.ID.String(), Iat: unix(now), Exp: unix(exp),
		VFolderID: target.VFolderID.String(), QuotaScopeID: target.QuotaScopeID, Volume: target.VolumeName,
		Operations: ops, PathPrefix: grant.PathPrefix, ReadOnly: grant.ReadOnly(),
	})
	if err != nil {
		return vfolder.FileToken{}, errcode.NewEntity(vfolder.Type(), code, errcode.Internal).WithMsg("the file token could not be signed")
	}
	return vfolder.FileToken{Token: tok, URL: p.clientAPI, ExpiresAt: exp}, nil
}
