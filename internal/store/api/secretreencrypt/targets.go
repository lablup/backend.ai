package secretreencryptstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/secretreencrypt"
	"github.com/lablup/backend.ai/internal/store/api/secretreencrypt/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// stored is the id and the stored value of a row.
type stored struct {
	id    uuid.UUID
	value string
}

// target is one secret column: the rows after an id in id order, and the conditional write of
// one value. A column joins the pass by being listed in newTargets.
type target interface {
	column() *secretcol.Column
	name() secretreencrypt.Column
	// list returns at most limit rows with an id after `after` that hold a value.
	list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error)
	// replace writes the swap and returns whether the row still held the value it read.
	replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error)
}

// swap is the conditional write of one row: next replaces prev only while the row holds prev.
type swap struct {
	id         uuid.UUID
	prev, next string
}

// newTargets returns the secret columns the pass covers.
func newTargets(q *sqlgen.Queries, pool *secret.Pool) ([]target, error) {
	cred, err := secretcol.New(pool, schema.CredentialsSecret)
	if err != nil {
		return nil, err
	}
	channel, err := secretcol.New(pool, schema.NotificationChannelsSecret)
	if err != nil {
		return nil, err
	}
	ssh, err := secretcol.New(pool, schema.SSHKeypairsPrivateKey)
	if err != nil {
		return nil, err
	}
	provider, err := secretcol.New(pool, schema.AuthProvidersSecret)
	if err != nil {
		return nil, err
	}
	refresh, err := secretcol.NewRowBound(pool, schema.UserIdentitiesRefreshToken)
	if err != nil {
		return nil, err
	}
	carry, err := secretcol.NewRowBound(pool, schema.LoginChallengesCarry)
	if err != nil {
		return nil, err
	}
	idToken, err := secretcol.NewRowBound(pool, schema.LoginSessionsIDToken)
	if err != nil {
		return nil, err
	}
	// users.totp_key has the column associated data like the secret columns of the entity rows
	// (credentials.secret, ssh_keypairs.private_key); only the secrets of the login rows are row bound.
	totp, err := secretcol.New(pool, schema.UsersTotpKey)
	if err != nil {
		return nil, err
	}
	source, err := secretcol.New(pool, schema.DataSourcesSecret)
	if err != nil {
		return nil, err
	}
	dependency, err := secretcol.NewRowBound(pool, schema.DeploymentGroupDependenciesToken)
	if err != nil {
		return nil, err
	}
	chat, err := secretcol.NewRowBound(pool, schema.ChatConnectionsAPIKey)
	if err != nil {
		return nil, err
	}
	return []target{
		credentialSecret{q: q, col: cred},
		notificationChannelSecret{q: q, col: channel},
		sshPrivateKey{q: q, col: ssh},
		authProviderSecret{q: q, col: provider},
		userIdentityRefreshToken{q: q, col: refresh},
		loginChallengeCarry{q: q, col: carry},
		loginSessionIDToken{q: q, col: idToken},
		userTotpKey{q: q, col: totp},
		dataSourceSecret{q: q, col: source},
		deploymentGroupDependencyToken{q: q, col: dependency},
		chatConnectionAPIKey{q: q, col: chat},
	}, nil
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

type credentialSecret struct {
	q   *sqlgen.Queries
	col *secretcol.Column
}

func (t credentialSecret) column() *secretcol.Column    { return t.col }
func (t credentialSecret) name() secretreencrypt.Column { return secretreencrypt.Column(t.col.AAD()) }

func (t credentialSecret) list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error) {
	rows, err := t.q.ListCredentialSecrets(ctx, db, sqlgen.ListCredentialSecretsParams{After: after, PageSize: limit})
	if err != nil {
		return nil, err
	}
	out := make([]stored, len(rows))
	for i, r := range rows {
		out[i] = stored{id: r.ID, value: r.Stored}
	}
	return out, nil
}

func (t credentialSecret) replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error) {
	n, err := t.q.ReplaceCredentialSecret(ctx, db, sqlgen.ReplaceCredentialSecretParams{ID: sw.id, OldValue: sw.prev, NewValue: sw.next})
	return n > 0, err
}

type notificationChannelSecret struct {
	q   *sqlgen.Queries
	col *secretcol.Column
}

func (t notificationChannelSecret) column() *secretcol.Column { return t.col }
func (t notificationChannelSecret) name() secretreencrypt.Column {
	return secretreencrypt.Column(t.col.AAD())
}

func (t notificationChannelSecret) list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error) {
	rows, err := t.q.ListNotificationChannelSecrets(ctx, db, sqlgen.ListNotificationChannelSecretsParams{After: after, PageSize: limit})
	if err != nil {
		return nil, err
	}
	out := make([]stored, len(rows))
	for i, r := range rows {
		out[i] = stored{id: r.ID, value: r.Stored}
	}
	return out, nil
}

func (t notificationChannelSecret) replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error) {
	n, err := t.q.ReplaceNotificationChannelSecret(ctx, db, sqlgen.ReplaceNotificationChannelSecretParams{ID: sw.id, OldValue: text(sw.prev), NewValue: text(sw.next)})
	return n > 0, err
}

type sshPrivateKey struct {
	q   *sqlgen.Queries
	col *secretcol.Column
}

func (t sshPrivateKey) column() *secretcol.Column    { return t.col }
func (t sshPrivateKey) name() secretreencrypt.Column { return secretreencrypt.Column(t.col.AAD()) }

func (t sshPrivateKey) list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error) {
	rows, err := t.q.ListSSHKeypairPrivateKeys(ctx, db, sqlgen.ListSSHKeypairPrivateKeysParams{After: after, PageSize: limit})
	if err != nil {
		return nil, err
	}
	out := make([]stored, len(rows))
	for i, r := range rows {
		out[i] = stored{id: r.ID, value: r.Stored}
	}
	return out, nil
}

func (t sshPrivateKey) replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error) {
	n, err := t.q.ReplaceSSHKeypairPrivateKey(ctx, db, sqlgen.ReplaceSSHKeypairPrivateKeyParams{ID: sw.id, OldValue: text(sw.prev), NewValue: text(sw.next)})
	return n > 0, err
}

type authProviderSecret struct {
	q   *sqlgen.Queries
	col *secretcol.Column
}

func (t authProviderSecret) column() *secretcol.Column    { return t.col }
func (t authProviderSecret) name() secretreencrypt.Column { return secretreencrypt.Column(t.col.AAD()) }

func (t authProviderSecret) list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error) {
	rows, err := t.q.ListAuthProviderSecrets(ctx, db, sqlgen.ListAuthProviderSecretsParams{After: after, PageSize: limit})
	if err != nil {
		return nil, err
	}
	out := make([]stored, len(rows))
	for i, r := range rows {
		out[i] = stored{id: r.ID, value: r.Stored}
	}
	return out, nil
}

func (t authProviderSecret) replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error) {
	n, err := t.q.ReplaceAuthProviderSecret(ctx, db, sqlgen.ReplaceAuthProviderSecretParams{ID: sw.id, OldValue: text(sw.prev), NewValue: text(sw.next)})
	return n > 0, err
}

type userIdentityRefreshToken struct {
	q   *sqlgen.Queries
	col *secretcol.Column
}

func (t userIdentityRefreshToken) column() *secretcol.Column { return t.col }
func (t userIdentityRefreshToken) name() secretreencrypt.Column {
	return secretreencrypt.Column(t.col.AAD())
}

func (t userIdentityRefreshToken) list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error) {
	rows, err := t.q.ListUserIdentityRefreshTokens(ctx, db, sqlgen.ListUserIdentityRefreshTokensParams{After: after, PageSize: limit})
	if err != nil {
		return nil, err
	}
	out := make([]stored, len(rows))
	for i, r := range rows {
		out[i] = stored{id: r.ID, value: r.Stored}
	}
	return out, nil
}

func (t userIdentityRefreshToken) replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error) {
	n, err := t.q.ReplaceUserIdentityRefreshToken(ctx, db, sqlgen.ReplaceUserIdentityRefreshTokenParams{ID: sw.id, OldValue: text(sw.prev), NewValue: text(sw.next)})
	return n > 0, err
}

type loginChallengeCarry struct {
	q   *sqlgen.Queries
	col *secretcol.Column
}

func (t loginChallengeCarry) column() *secretcol.Column { return t.col }
func (t loginChallengeCarry) name() secretreencrypt.Column {
	return secretreencrypt.Column(t.col.AAD())
}

func (t loginChallengeCarry) list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error) {
	rows, err := t.q.ListLoginChallengeCarries(ctx, db, sqlgen.ListLoginChallengeCarriesParams{After: after, PageSize: limit})
	if err != nil {
		return nil, err
	}
	out := make([]stored, len(rows))
	for i, r := range rows {
		out[i] = stored{id: r.ID, value: r.Stored}
	}
	return out, nil
}

func (t loginChallengeCarry) replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error) {
	n, err := t.q.ReplaceLoginChallengeCarry(ctx, db, sqlgen.ReplaceLoginChallengeCarryParams{ID: sw.id, OldValue: text(sw.prev), NewValue: text(sw.next)})
	return n > 0, err
}

type loginSessionIDToken struct {
	q   *sqlgen.Queries
	col *secretcol.Column
}

func (t loginSessionIDToken) column() *secretcol.Column { return t.col }
func (t loginSessionIDToken) name() secretreencrypt.Column {
	return secretreencrypt.Column(t.col.AAD())
}

func (t loginSessionIDToken) list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error) {
	rows, err := t.q.ListLoginSessionIDTokens(ctx, db, sqlgen.ListLoginSessionIDTokensParams{After: after, PageSize: limit})
	if err != nil {
		return nil, err
	}
	out := make([]stored, len(rows))
	for i, r := range rows {
		out[i] = stored{id: r.ID, value: r.Stored}
	}
	return out, nil
}

func (t loginSessionIDToken) replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error) {
	n, err := t.q.ReplaceLoginSessionIDToken(ctx, db, sqlgen.ReplaceLoginSessionIDTokenParams{ID: sw.id, OldValue: text(sw.prev), NewValue: text(sw.next)})
	return n > 0, err
}

type userTotpKey struct {
	q   *sqlgen.Queries
	col *secretcol.Column
}

func (t userTotpKey) column() *secretcol.Column { return t.col }
func (t userTotpKey) name() secretreencrypt.Column {
	return secretreencrypt.Column(t.col.AAD())
}

func (t userTotpKey) list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error) {
	rows, err := t.q.ListUserTotpKeys(ctx, db, sqlgen.ListUserTotpKeysParams{After: after, PageSize: limit})
	if err != nil {
		return nil, err
	}
	out := make([]stored, len(rows))
	for i, r := range rows {
		out[i] = stored{id: r.ID, value: r.Stored}
	}
	return out, nil
}

func (t userTotpKey) replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error) {
	n, err := t.q.ReplaceUserTotpKey(ctx, db, sqlgen.ReplaceUserTotpKeyParams{ID: sw.id, OldValue: text(sw.prev), NewValue: text(sw.next)})
	return n > 0, err
}

type dataSourceSecret struct {
	q   *sqlgen.Queries
	col *secretcol.Column
}

func (t dataSourceSecret) column() *secretcol.Column    { return t.col }
func (t dataSourceSecret) name() secretreencrypt.Column { return secretreencrypt.Column(t.col.AAD()) }

func (t dataSourceSecret) list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error) {
	rows, err := t.q.ListDataSourceSecrets(ctx, db, sqlgen.ListDataSourceSecretsParams{After: after, PageSize: limit})
	if err != nil {
		return nil, err
	}
	out := make([]stored, len(rows))
	for i, r := range rows {
		out[i] = stored{id: r.ID, value: r.Stored}
	}
	return out, nil
}

func (t dataSourceSecret) replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error) {
	n, err := t.q.ReplaceDataSourceSecret(ctx, db, sqlgen.ReplaceDataSourceSecretParams{ID: sw.id, OldValue: text(sw.prev), NewValue: text(sw.next)})
	return n > 0, err
}

type deploymentGroupDependencyToken struct {
	q   *sqlgen.Queries
	col *secretcol.Column
}

func (t deploymentGroupDependencyToken) column() *secretcol.Column { return t.col }
func (t deploymentGroupDependencyToken) name() secretreencrypt.Column {
	return secretreencrypt.Column(t.col.AAD())
}

func (t deploymentGroupDependencyToken) list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error) {
	rows, err := t.q.ListDeploymentGroupDependencyTokens(ctx, db, sqlgen.ListDeploymentGroupDependencyTokensParams{After: after, PageSize: limit})
	if err != nil {
		return nil, err
	}
	out := make([]stored, len(rows))
	for i, r := range rows {
		out[i] = stored{id: r.ID, value: r.Stored}
	}
	return out, nil
}

func (t deploymentGroupDependencyToken) replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error) {
	n, err := t.q.ReplaceDeploymentGroupDependencyToken(ctx, db, sqlgen.ReplaceDeploymentGroupDependencyTokenParams{ID: sw.id, OldValue: text(sw.prev), NewValue: text(sw.next)})
	return n > 0, err
}

type chatConnectionAPIKey struct {
	q   *sqlgen.Queries
	col *secretcol.Column
}

func (t chatConnectionAPIKey) column() *secretcol.Column { return t.col }
func (t chatConnectionAPIKey) name() secretreencrypt.Column {
	return secretreencrypt.Column(t.col.AAD())
}

func (t chatConnectionAPIKey) list(ctx context.Context, db sqlgen.DBTX, after uuid.UUID, limit int32) ([]stored, error) {
	rows, err := t.q.ListChatConnectionAPIKeys(ctx, db, sqlgen.ListChatConnectionAPIKeysParams{After: after, PageSize: limit})
	if err != nil {
		return nil, err
	}
	out := make([]stored, len(rows))
	for i, r := range rows {
		out[i] = stored{id: r.ID, value: r.Stored}
	}
	return out, nil
}

func (t chatConnectionAPIKey) replace(ctx context.Context, db sqlgen.DBTX, sw swap) (bool, error) {
	n, err := t.q.ReplaceChatConnectionAPIKey(ctx, db, sqlgen.ReplaceChatConnectionAPIKeyParams{ID: sw.id, OldValue: text(sw.prev), NewValue: text(sw.next)})
	return n > 0, err
}
