package workergatewayauth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/gatewayauth/internal/sqlgen"
)

// Store keeps the records of the settings of the Gateways. Build it with New.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlgen.Queries
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker gateway auth store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New()}, nil
}

// Targets returns the authenticated ingress gateways that are a Gateway, in the order of their ids. A
// token older than rotateAfter is due for a rotation.
func (s *Store) Targets(ctx context.Context, rotateAfter time.Duration) ([]gatewayauth.Target, error) {
	rows, err := s.q.ListGatewayAuthTargets(ctx, s.pool, interval(rotateAfter))
	if err != nil {
		return nil, fmt.Errorf("find the authenticated ingress gateways: %w", err)
	}
	out := make([]gatewayauth.Target, 0, len(rows))
	for _, r := range rows {
		t := gatewayauth.Target{
			IngressGatewayID: r.IngressGatewayID,
			Location:         gatewayauth.Location{Environment: r.ExecutionEnvironmentID, Namespace: r.GatewayNamespace, Name: r.GatewayName},
			TokenValid:       r.TokenValid,
			RotationDue:      r.RotationDue,
		}
		if r.Recorded {
			t.Record = &gatewayauth.Record{
				Location: t.Location, IngressGatewayID: r.RecordIngressGatewayID, TokenHash: r.TokenHash,
				State: gatewayauth.State(r.State), Reason: r.FailureReason,
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// IssueToken saves hash as a component token of the ingress gateway and records it as the token of its
// Gateway, which is pending from now. It reports false, and writes nothing, when the ingress gateway is
// no longer an authenticated one of the Gateway.
func (s *Store) IssueToken(ctx context.Context, target gatewayauth.Target, hash []byte) (bool, error) {
	issued := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		held, err := s.lock(ctx, tx, gatewayauth.Write{IngressGatewayID: target.IngressGatewayID, Location: target.Location})
		if err != nil || !held {
			return err
		}
		if err := s.q.AddComponentToken(ctx, tx, sqlgen.AddComponentTokenParams{IngressGatewayID: target.IngressGatewayID, TokenHash: hash}); err != nil {
			return err
		}
		issued = true
		return s.q.SetGatewayAuthToken(ctx, tx, sqlgen.SetGatewayAuthTokenParams{
			ExecutionEnvironmentID: target.Location.Environment,
			GatewayNamespace:       target.Location.Namespace,
			GatewayName:            target.Location.Name,
			IngressGatewayID:       target.IngressGatewayID.UUID(),
			TokenHash:              hash,
		})
	})
	if err != nil {
		return false, fmt.Errorf("issue the component token of the ingress gateway %s: %w", target.IngressGatewayID, err)
	}
	return issued, nil
}

// SetState saves the state of the Gateway of the ingress gateway of w. It reports whether the record has
// that state when the call ends, also when it had it already, which writes nothing. It is false
// when the ingress gateway left the Gateway, when the record has another token than the one read, or when
// an applied state has no token the api takes.
func (s *Store) SetState(ctx context.Context, w gatewayauth.Write) (bool, error) {
	held := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.lock(ctx, tx, w)
		if err != nil || !locked {
			return err
		}
		held, err = s.setState(ctx, tx, w)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("save the gateway auth state of the ingress gateway %s: %w", w.IngressGatewayID, err)
	}
	return held, nil
}

func (s *Store) setState(ctx context.Context, tx pgx.Tx, w gatewayauth.Write) (bool, error) {
	err := s.q.TakeGatewayAuth(ctx, tx, sqlgen.TakeGatewayAuthParams{
		ExecutionEnvironmentID: w.Location.Environment,
		GatewayNamespace:       w.Location.Namespace,
		GatewayName:            w.Location.Name,
		IngressGatewayID:       w.IngressGatewayID.UUID(),
	})
	if err != nil {
		return false, err
	}
	err = s.q.SetGatewayAuthState(ctx, tx, sqlgen.SetGatewayAuthStateParams{
		State:                  string(w.State),
		FailureReason:          w.Reason,
		ExecutionEnvironmentID: w.Location.Environment,
		GatewayNamespace:       w.Location.Namespace,
		GatewayName:            w.Location.Name,
		IngressGatewayID:       w.IngressGatewayID.UUID(),
		TokenHash:              w.TokenHash,
	})
	if err != nil {
		return false, err
	}
	return s.q.HasGatewayAuthState(ctx, tx, sqlgen.HasGatewayAuthStateParams{
		State:                  string(w.State),
		FailureReason:          w.Reason,
		ExecutionEnvironmentID: w.Location.Environment,
		GatewayNamespace:       w.Location.Namespace,
		GatewayName:            w.Location.Name,
		IngressGatewayID:       w.IngressGatewayID.UUID(),
		TokenHash:              w.TokenHash,
	})
}

// lock holds the ingress gateway of w on its Gateway until the end of the transaction.
func (s *Store) lock(ctx context.Context, tx pgx.Tx, w gatewayauth.Write) (bool, error) {
	n, err := s.q.LockGatewayAuthIngressGateway(ctx, tx, sqlgen.LockGatewayAuthIngressGatewayParams{
		ID:                     w.IngressGatewayID,
		ExecutionEnvironmentID: w.Location.Environment,
		GatewayNamespace:       w.Location.Namespace,
		GatewayName:            w.Location.Name,
	})
	return n > 0, err
}

// MarkUnused records the time the Gateways that no authenticated ingress gateway uses became unused, and
// makes them pending.
func (s *Store) MarkUnused(ctx context.Context) error {
	if _, err := s.q.MarkUnusedGatewayAuths(ctx, s.pool); err != nil {
		return fmt.Errorf("mark the unused gateway auths: %w", err)
	}
	return nil
}

// Unused returns the records of the Gateways unused for unusedFor or longer.
func (s *Store) Unused(ctx context.Context, unusedFor time.Duration) ([]gatewayauth.Record, error) {
	rows, err := s.q.ListUnusedGatewayAuths(ctx, s.pool, interval(unusedFor))
	if err != nil {
		return nil, fmt.Errorf("find the unused gateway auths: %w", err)
	}
	out := make([]gatewayauth.Record, 0, len(rows))
	for _, r := range rows {
		out = append(out, gatewayauth.Record{
			Location:         gatewayauth.Location{Environment: r.ExecutionEnvironmentID, Namespace: r.GatewayNamespace, Name: r.GatewayName},
			IngressGatewayID: r.IngressGatewayID, TokenHash: r.TokenHash, State: gatewayauth.State(r.State), Reason: r.FailureReason,
		})
	}
	return out, nil
}

// SetUnusedReason saves why the settings of an unused Gateway are kept.
func (s *Store) SetUnusedReason(ctx context.Context, at gatewayauth.Location, reason string) error {
	err := s.q.SetUnusedGatewayAuthReason(ctx, s.pool, sqlgen.SetUnusedGatewayAuthReasonParams{
		FailureReason:          reason,
		ExecutionEnvironmentID: at.Environment,
		GatewayNamespace:       at.Namespace,
		GatewayName:            at.Name,
	})
	if err != nil {
		return fmt.Errorf("save why the gateway auth of %s is kept: %w", at.Name, err)
	}
	return nil
}

// Forget deletes the record of an unused Gateway. Call it once its settings are deleted. A record
// that is used again is kept.
func (s *Store) Forget(ctx context.Context, at gatewayauth.Location) error {
	err := s.q.DeleteUnusedGatewayAuth(ctx, s.pool, sqlgen.DeleteUnusedGatewayAuthParams{
		ExecutionEnvironmentID: at.Environment,
		GatewayNamespace:       at.Namespace,
		GatewayName:            at.Name,
	})
	if err != nil {
		return fmt.Errorf("delete the gateway auth of %s: %w", at.Name, err)
	}
	return nil
}

// PublicFrontends returns the deletion of the settings of the Gateway, with the frontends of the
// public group whose ingress gateway is that Gateway now, each with the host name of its current
// address, whose routes may stay.
func (s *Store) PublicFrontends(ctx context.Context, at gatewayauth.Location) (gatewayauth.Deletion, error) {
	deletion := gatewayauth.Deletion{Gateway: at.Name}
	rows, err := s.q.ListPublicFrontends(ctx, s.pool, sqlgen.ListPublicFrontendsParams{
		ExecutionEnvironmentID: at.Environment,
		GatewayNamespace:       at.Namespace,
		GatewayName:            at.Name,
	})
	if err != nil {
		return deletion, fmt.Errorf("find the public frontends of the Gateway %s: %w", at.Name, err)
	}
	deletion.PublicHosts = make(map[ingressfrontend.FrontendID]string, len(rows))
	for _, r := range rows {
		deletion.PublicHosts[r.ID] = appaddress.Hostname(r.Subdomain, r.Domain)
	}
	return deletion, nil
}

// Deletable reports whether the Gateway is still unused.
func (s *Store) Deletable(ctx context.Context, at gatewayauth.Location) (bool, error) {
	ok, err := s.q.IsGatewayAuthDeletable(ctx, s.pool, sqlgen.IsGatewayAuthDeletableParams{
		ExecutionEnvironmentID: at.Environment,
		GatewayNamespace:       at.Namespace,
		GatewayName:            at.Name,
	})
	if err != nil {
		return false, fmt.Errorf("check the gateway auth of %s: %w", at.Name, err)
	}
	return ok, nil
}

// DeleteOldTokens deletes the tokens other than the applied one of each ingress gateway whose Gateway has
// been applied for appliedFor, that has no record of another Gateway and whose execution
// environment has no other record that has not been applied for appliedFor. It returns how many.
func (s *Store) DeleteOldTokens(ctx context.Context, appliedFor time.Duration) (int, error) {
	n, err := s.q.DeleteOldComponentTokens(ctx, s.pool, interval(appliedFor))
	if err != nil {
		return 0, fmt.Errorf("delete the old component tokens: %w", err)
	}
	return int(n), nil
}

func interval(d time.Duration) pgtype.Interval {
	return pgtype.Interval{Microseconds: d.Microseconds(), Valid: true}
}
