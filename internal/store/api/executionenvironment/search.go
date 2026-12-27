package executionenvironmentstore

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the whole table. The gate is the global READ. It reads from the
// standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in executionenvironment.SearchInput) (query.Result[executionenvironment.ExecutionEnvironment], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

func (s *Store) searchQuery(in executionenvironment.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f executionenvironment.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ExecutionEnvironmentsID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.ExecutionEnvironmentsName, *f.Name))
	}
	if f.Kind != nil {
		cs = append(cs, search.Match(schema.ExecutionEnvironmentsKind, *f.Kind))
	}
	if f.Namespace != nil {
		cs = append(cs, search.MatchNullable(schema.ExecutionEnvironmentsNamespace, *f.Namespace))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ExecutionEnvironmentsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ExecutionEnvironmentsUpdatedAt, *f.UpdatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []executionenvironment.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the id column into a condition.
func uuidCond(col schema.Col[entity.ExecutionEnvironmentID], f query.UUIDFilter) search.Cond {
	id := entity.NewID[entity.ExecutionEnvironmentKind]
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(uuidConds(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

func uuidConds(col schema.Col[entity.ExecutionEnvironmentID], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[entity.ExecutionEnvironmentKind](id))
	}
	return out
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ExecutionEnvironmentsID, schema.ExecutionEnvironmentsName, schema.ExecutionEnvironmentsKind,
		schema.ExecutionEnvironmentsAPIAddress, schema.ExecutionEnvironmentsCaBundle, schema.ExecutionEnvironmentsCredentialID,
		schema.ExecutionEnvironmentsNamespace, schema.ExecutionEnvironmentsDataGid,
		schema.ExecutionEnvironmentsNodeLabelKey, schema.ExecutionEnvironmentsCreatedAt, schema.ExecutionEnvironmentsUpdatedAt,
		schema.ExecutionEnvironmentsGpuDriver, schema.ExecutionEnvironmentsGpuDeviceClass, schema.ExecutionEnvironmentsGpuMemoryCapacity,
		schema.ExecutionEnvironmentsGpuModelAttribute, schema.ExecutionEnvironmentsGpuGenerationAttribute, schema.ExecutionEnvironmentsGpuUUIDAttribute,
		schema.ExecutionEnvironmentsGpuDeviceAttributes, schema.ExecutionEnvironmentsEntrypointImage,
		schema.ExecutionEnvironmentsKernelServiceAccount, schema.ExecutionEnvironmentsVolumePvcPrefix, schema.ExecutionEnvironmentsClusterDomain,
		schema.ExecutionEnvironmentsDisablePodGroups, schema.ExecutionEnvironmentsNetworkIsolation, schema.ExecutionEnvironmentsGatewayNamespace,
	}
}

// scanner reads a row of execution_environments.
type scanner struct{}

func (scanner) Scan(r search.Row) (executionenvironment.ExecutionEnvironment, error) {
	var v executionenvironment.ExecutionEnvironment
	var created, updated time.Time
	var kind string
	var attributes []byte
	if err := r.Scan(&v.ID, &v.Name, &kind, &v.APIAddress, &v.CABundle, &v.CredentialID, &v.Namespace, &v.DataGID, &v.NodeLabelKey, &created, &updated,
		&v.GPUDriver, &v.GPUDeviceClass, &v.GPUMemoryCapacity, &v.GPUModelAttribute, &v.GPUGenerationAttribute, &v.GPUUUIDAttribute, &attributes, &v.EntrypointImage, &v.KernelServiceAccount, &v.VolumePVCPrefix, &v.ClusterDomain, &v.DisablePodGroups, &v.NetworkIsolation, &v.GatewayNamespace); err != nil {
		return executionenvironment.ExecutionEnvironment{}, err
	}
	var err error
	if v.GPUDeviceAttributes, err = executionenvironment.DecodeStringMap(attributes); err != nil {
		return executionenvironment.ExecutionEnvironment{}, err
	}
	v.Kind = executionenvironment.Kind(kind)
	v.CreatedAt, v.UpdatedAt = created, updated
	return v, nil
}
