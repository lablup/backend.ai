package workerexecutionenvironment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/worker/executionenvironment/internal/sqlgen"
)

// Store reads the execution environments. Build it with New.
type Store struct {
	pool   *pgxpool.Pool
	q      *sqlgen.Queries
	secret *secretcol.Column
}

// New returns a Store on the primary pool. secrets decrypts the secret of the credentials.
func New(pool *pgxpool.Pool, secrets *secret.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker execution environment store: pool is required")
	}
	col, err := secretcol.New(secrets, schema.CredentialsSecret)
	if err != nil {
		return nil, fmt.Errorf("worker execution environment store: %w", err)
	}
	return &Store{pool: pool, q: sqlgen.New(), secret: col}, nil
}

// List returns every execution environment in the order of its id, with the material of a ready
// credential. An environment whose credential does not decrypt is listed with `Unavailable` set
// and logged, so the others are still built and the registry keeps what it has of that one.
func (s *Store) List(ctx context.Context) ([]executionenvironment.Registration, error) {
	rows, err := s.q.ListRegistrations(ctx, s.pool)
	if err != nil {
		return nil, fmt.Errorf("read the execution environments: %w", err)
	}
	out := make([]executionenvironment.Registration, 0, len(rows))
	for _, r := range rows {
		reg := executionenvironment.Registration{
			ExecutionEnvironment: executionenvironment.ExecutionEnvironment{
				ID:           r.ID,
				Name:         r.Name,
				Kind:         executionenvironment.Kind(r.Kind),
				APIAddress:   textPtr(r.ApiAddress),
				CABundle:     textPtr(r.CaBundle),
				CredentialID: r.CredentialID,
				Namespace:    textPtr(r.Namespace),
				CreatedAt:    r.CreatedAt.Time,
				UpdatedAt:    r.UpdatedAt.Time,
			},
		}
		reg.CredentialUpdatedAt = r.CredentialUpdatedAt.Time
		reg.NodeLabelKey = textPtr(r.NodeLabelKey)
		if len(r.ClusterGroupIds) > 0 {
			group := entity.NewID[entity.ResourceGroupKind](r.ClusterGroupIds[0])
			reg.ClusterGroupID = &group
		}
		reg.GPUDriver = textPtr(r.GpuDriver)
		reg.GPUDeviceClass = textPtr(r.GpuDeviceClass)
		reg.GPUMemoryCapacity = textPtr(r.GpuMemoryCapacity)
		reg.GPUModelAttribute = textPtr(r.GpuModelAttribute)
		reg.GPUGenerationAttribute = textPtr(r.GpuGenerationAttribute)
		reg.GPUUUIDAttribute = textPtr(r.GpuUuidAttribute)
		reg.EntrypointImage = textPtr(r.EntrypointImage)
		reg.KernelServiceAccount = textPtr(r.KernelServiceAccount)
		reg.VolumePVCPrefix = textPtr(r.VolumePvcPrefix)
		reg.ClusterDomain = textPtr(r.ClusterDomain)
		reg.DisablePodGroups = r.DisablePodGroups
		reg.NetworkIsolation = r.NetworkIsolation
		reg.GatewayNamespace = textPtr(r.GatewayNamespace)
		var attributesErr error
		reg.GPUDeviceAttributes, attributesErr = executionenvironment.DecodeStringMap(r.GpuDeviceAttributes)
		if err := attributesErr; err != nil {
			slog.ErrorContext(ctx, "read the device settings of the execution environment failed", "environment", r.Name, "error", err)
			reg.Unavailable = "the device attributes are not an object of strings"
			out = append(out, reg)
			continue
		}
		if r.DataGid.Valid {
			gid := r.DataGid.Int32
			reg.DataGID = &gid
		}
		if r.CredentialID != nil && r.CredentialKind.Valid {
			plain, err := s.secret.Decrypt(ctx, r.CredentialSecret.String)
			if err != nil {
				slog.ErrorContext(ctx, "decrypt the credential of the execution environment failed", "environment", r.Name, "error", err)
				reg.Unavailable = "the credential does not decrypt"
				out = append(out, reg)
				continue
			}
			reg.Credential = &executionenvironment.CredentialMaterial{Kind: r.CredentialKind.String, Settings: r.CredentialSettings, Secret: []byte(plain)}
		}
		out = append(out, reg)
	}
	return out, nil
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	s := t.String
	return &s
}

// RecordCapabilities writes what the environment can do when it differs from the row. It leaves
// updated_at, by which the registry sees a change of the registration.
func (s *Store) RecordCapabilities(ctx context.Context, id entity.ExecutionEnvironmentID, c executionenvironment.Capabilities) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("write the capabilities: %w", err)
	}
	if err := s.q.RecordCapabilities(ctx, s.pool, sqlgen.RecordCapabilitiesParams{ID: id, Capabilities: raw}); err != nil {
		return fmt.Errorf("record the capabilities: %w", err)
	}
	return nil
}
