package secretreencryptstore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/secretreencrypt"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
	// Secrets decrypts the stored values and encrypts them through its write provider.
	Secrets *secret.Pool
}

// Store runs the operations of the stored secrets. Build it with New.
type Store struct {
	env pipeline.Env
	e   *engine
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("secret store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("secret store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("secret store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("secret store: Positions is required")
	case d.Secrets == nil:
		return nil, errors.New("secret store: Secrets is required")
	}
	e, err := newEngine(d.Secrets)
	if err != nil {
		return nil, err
	}
	st := &Store{env: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, e: e}
	// The compile-time check that the store is what the API calls.
	var _ secretreencrypt.Secrets = st
	return st, nil
}

// Status counts the stored secrets of every column per provider and key id. A superadmin and a
// monitor may read it.
func (s *Store) Status(ctx context.Context) (secretreencrypt.Status, error) {
	return pipeline.Read(ctx, s.env, statusRead{e: s.e})
}

// Reencrypt encrypts every stored secret again through the write provider, column by column
// and chunk by chunk, and returns what the pass did and the status after it. Only a superadmin
// may run it: the first chunk is refused for any other role and nothing is written. Every
// chunk is its own transaction and its own audit entry. A failure stops the pass; what the
// earlier chunks wrote is valid, and a new pass continues.
func (s *Store) Reencrypt(ctx context.Context) (secretreencrypt.Result, error) {
	var res secretreencrypt.Result
	for _, t := range s.e.targets {
		after := uuid.Nil
		for {
			c, err := pipeline.Write(ctx, s.env, chunkWrite{e: s.e, t: t, after: after})
			if err != nil {
				return secretreencrypt.Result{}, err
			}
			res.Scanned += c.scanned
			res.Reencrypted += c.reencrypted
			if c.done() {
				break
			}
			after = c.last
		}
	}
	st, err := s.Status(ctx)
	if err != nil {
		return secretreencrypt.Result{}, err
	}
	res.Status = st
	return res, nil
}

// statusRead is the read of the status, a global READ.
type statusRead struct{ e *engine }

func (statusRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: secretreencrypt.StatusOperation()}
}

// ReadTarget is the primary: the status after a pass must see the pass.
func (statusRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r statusRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (secretreencrypt.Status, error) {
	return r.e.status(ctx, tx)
}

// chunkWrite is one chunk of a pass, a superadmin operation.
type chunkWrite struct {
	e     *engine
	t     target
	after uuid.UUID
}

func (chunkWrite) Requirement() rbac.Requirement {
	return rbac.SuperadminRequirement{Op: secretreencrypt.ReencryptOperation()}
}

// AuditDetail names the column of the chunk: the column is not an entity id.
func (w chunkWrite) AuditDetail() string { return string(w.t.name()) }

func (w chunkWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (chunk, error) {
	return w.e.reencryptChunk(ctx, tx, w.t, w.after)
}
