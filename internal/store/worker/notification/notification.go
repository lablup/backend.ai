package workernotification

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/notification/internal/sqlgen"
)

// Store keeps the deliveries. Build it with New.
type Store struct {
	pool   *pgxpool.Pool
	q      *sqlgen.Queries
	secret *secretcol.Column
}

// New returns a Store on the primary pool. secrets decrypts the secret of the channels.
func New(pool *pgxpool.Pool, secrets *secret.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker notification store: pool is required")
	}
	col, err := secretcol.New(secrets, schema.NotificationChannelsSecret)
	if err != nil {
		return nil, fmt.Errorf("worker notification store: %w", err)
	}
	return &Store{pool: pool, q: sqlgen.New(), secret: col}, nil
}

// channelKind is the entity kind of the enabled states of the channel types in
// entity_extensions.
func channelKind() string { return string(entity.NotificationChannelKind{}.Type()) }

// Collect adds the deliveries of the new state changes of every enabled rule to a channel of
// channelTypes and returns how many it added. The read position of a rule that adds none (its
// rule type is not sent, or its channel is of another type, disabled or off) moves all the
// same, so a delivery added later does not report the past. A rule whose collection failed
// does not stop the others; the errors are joined.
func (s *Store) Collect(ctx context.Context, overlap time.Duration, channelTypes []string) (int, error) {
	rules, err := s.q.ListCollectableRules(ctx, s.pool)
	if err != nil {
		return 0, fmt.Errorf("list the notification rules: %w", err)
	}
	var added int
	var errs []error
	for _, r := range rules {
		sel, ok := notificationdispatch.RuleType(r.RuleType).Selector()
		if !ok {
			if err := s.q.AdvanceRule(ctx, s.pool, sqlgen.AdvanceRuleParams{OverlapSeconds: overlap.Seconds(), ID: r.ID}); err != nil {
				errs = append(errs, fmt.Errorf("move the read position of the notification rule %s: %w", r.ID, err))
			}
			continue
		}
		n, err := s.collectRule(ctx, r.ID, sel, collectScope{overlap: overlap, channelTypes: channelTypes})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		added += n
	}
	return added, errors.Join(errs...)
}

// collectScope is how a collection reads: how far back from the position and for which channel types.
type collectScope struct {
	overlap      time.Duration
	channelTypes []string
}

func (s *Store) collectRule(ctx context.Context, id entity.NotificationRuleID, sel notificationdispatch.Selector, scope collectScope) (int, error) {
	var added int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		n, err := s.q.CollectDeliveries(ctx, tx, sqlgen.CollectDeliveriesParams{
			RuleID: id, ChannelTypes: scope.channelTypes, ChannelKind: channelKind(), TargetType: sel.TargetType,
			FromStates: nonNil(sel.FromStates), ToStates: nonNil(sel.ToStates), IncludeFailure: sel.IncludeFailure,
		})
		if err != nil {
			return fmt.Errorf("collect the deliveries of the notification rule %s: %w", id, err)
		}
		added = int(n)
		if err := s.q.AdvanceRule(ctx, tx, sqlgen.AdvanceRuleParams{OverlapSeconds: scope.overlap.Seconds(), ID: id}); err != nil {
			return fmt.Errorf("move the read position of the notification rule %s: %w", id, err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return added, nil
}

// nonNil returns an empty slice for nil: pgx sends a nil slice as NULL, and cardinality(NULL) is
// NULL, which no row matches.
func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// Due returns at most limit pending deliveries whose next attempt has come and whose rule,
// channel and channel type are on.
func (s *Store) Due(ctx context.Context, limit int) ([]notificationdispatch.Due, error) {
	rows, err := s.q.ListDue(ctx, s.pool, sqlgen.ListDueParams{ChannelKind: channelKind(), Lim: int32(min(limit, math.MaxInt32))})
	if err != nil {
		return nil, fmt.Errorf("list the due deliveries: %w", err)
	}
	out := make([]notificationdispatch.Due, 0, len(rows))
	for _, r := range rows {
		d := notificationdispatch.Due{
			RuleID:           r.RuleID,
			HistoryID:        r.HistoryID,
			HistoryCreatedAt: r.HistoryCreatedAt.Time,
			RuleType:         notificationdispatch.RuleType(r.RuleType),
			Template:         r.MessageTemplate,
			Attempts:         int(r.Attempts),
			Channel:          notificationdispatch.Channel{Type: r.ChannelType, Settings: r.ChannelSettings},
			Data:             data(r),
		}
		if r.ChannelSecret != "" {
			plain, err := s.secret.Decrypt(ctx, r.ChannelSecret)
			if err != nil {
				d.Fault = "the secret of the channel does not decrypt"
			}
			d.Channel.Secret = plain
		}
		out = append(out, d)
	}
	return out, nil
}

// data returns the values the template of the rule type reads.
func data(r sqlgen.ListDueRow) map[string]string {
	stamp := r.HistoryCreatedAt.Time.UTC().Format(time.RFC3339)
	switch notificationdispatch.RuleType(r.RuleType) {
	case notificationdispatch.RuleSessionStarted, notificationdispatch.RuleSessionTerminated:
		return map[string]string{
			"session_id": r.TargetID.String(), "session_name": r.SessionName, "session_type": r.SessionType,
			"cluster_mode": r.ClusterMode, "status": r.ToState,
		}
	case notificationdispatch.RuleDeploymentStateChanged:
		return map[string]string{
			"deployment_id": r.TargetID.String(), "deployment_name": r.DeploymentName, "domain": r.DomainName,
			"project_id": r.ProjectID, "resource_group": r.ResourceGroup, "from_status": r.FromState,
			"to_status": r.ToState, "transition_result": r.Result, "event_timestamp": stamp,
			"endpoint_id": r.TargetID.String(), "endpoint_name": r.DeploymentName,
		}
	case notificationdispatch.RuleArtifactDownloadCompleted:
		return map[string]string{
			"artifact_id": r.ArtifactID, "artifact_name": r.ArtifactName, "artifact_type": r.ArtifactType,
			"registry_type": r.RegistryType, "registry_id": r.RegistryID, "version": r.ArtifactVersion,
			"status": r.ToState, "success": strconv.FormatBool(r.Result == string(history.ResultSuccess)),
			"digest": r.ArtifactDigest, "verification_result": r.VerificationResult,
		}
	}
	return map[string]string{}
}

// Succeeded records that the delivery was sent.
func (s *Store) Succeeded(ctx context.Context, ref notificationdispatch.Ref) error {
	if _, err := s.q.MarkSucceeded(ctx, s.pool, sqlgen.MarkSucceededParams{RuleID: ref.Rule, HistoryID: ref.History}); err != nil {
		return fmt.Errorf("record the delivery %s of the notification rule %s as sent: %w", ref.History, ref.Rule, err)
	}
	return nil
}

// Retry records a failed attempt of the delivery and sets the time of the next one.
func (s *Store) Retry(ctx context.Context, ref notificationdispatch.Ref, next time.Time, reason string) error {
	_, err := s.q.MarkRetry(ctx, s.pool, sqlgen.MarkRetryParams{
		NextAttemptAt: pgtype.Timestamptz{Time: next, Valid: true}, ErrorMessage: text(reason), RuleID: ref.Rule, HistoryID: ref.History,
	})
	if err != nil {
		return fmt.Errorf("record the failed attempt of the delivery %s of the notification rule %s: %w", ref.History, ref.Rule, err)
	}
	return nil
}

// Failed records that the delivery is given up.
func (s *Store) Failed(ctx context.Context, ref notificationdispatch.Ref, reason string) error {
	_, err := s.q.MarkFailed(ctx, s.pool, sqlgen.MarkFailedParams{ErrorMessage: text(reason), RuleID: ref.Rule, HistoryID: ref.History})
	if err != nil {
		return fmt.Errorf("record the delivery %s of the notification rule %s as failed: %w", ref.History, ref.Rule, err)
	}
	return nil
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }
