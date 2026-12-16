package sessionprofilestore

import (
	"encoding/json"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/sessionprofile/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	History   *history.Writer
	Positions *writepos.Recorder
	Wakeup    standard.Waker
}

// Store runs the operations of the session profile. Build it with New.
type Store struct {
	std      standard.Env
	rows     profileRows
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[sessionprofile.Profile]
	orders   search.OrderMap[sessionprofile.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("session profile store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("session profile store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("session profile store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("session profile store: Graph is required")
	case d.History == nil:
		return nil, errors.New("session profile store: History is required")
	case d.Positions == nil:
		return nil, errors.New("session profile store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("session profile store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.SessionProfiles,
		Entity:    sessionprofile.Type(),
		ID:        schema.SessionProfilesID,
		CreatedAt: schema.SessionProfilesCreatedAt,
		ScopeLinks: map[entity.Type]search.ScopeLink{
			entity.UserKind{}.Type():    {Key: schema.UsersSessionProfileID, Scope: schema.UsersID},
			entity.ProjectKind{}.Type(): {Key: schema.ProjectsSessionProfileID, Scope: schema.ProjectsID},
			entity.DomainKind{}.Type():  {Key: schema.DomainsSessionProfileID, Scope: schema.DomainsID},
		},
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		global:   d.Gate.GlobalID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, profileScanner{}),
		orders: search.OrderMap[sessionprofile.OrderField]{
			sessionprofile.OrderCreatedAt: search.Col(schema.SessionProfilesCreatedAt),
			sessionprofile.OrderName:      search.Col(schema.SessionProfilesName),
		},
	}
	s.rows = profileRows{s: s}
	return s, nil
}

// profileColumns are the columns profileScanner reads, in order.
func profileColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.SessionProfilesID, schema.SessionProfilesName, schema.SessionProfilesContainerUid,
		schema.SessionProfilesContainerMainGid, schema.SessionProfilesSupplementaryGids, schema.SessionProfilesUseSudo,
		schema.SessionProfilesClusterMode, schema.SessionProfilesInterpolationDelimiters,
		schema.SessionProfilesKernelImageID, schema.SessionProfilesKernelSharedMemory, schema.SessionProfilesKernelEnviron,
		schema.SessionProfilesKernelStartupCommand, schema.SessionProfilesKernelBootstrapScript,
		schema.SessionProfilesKernelBatchTimeoutSeconds, schema.SessionProfilesCreatedAt, schema.SessionProfilesUpdatedAt,
	}
}

// profileScanner reads a row of session_profiles. The slots and the mounts of the kernel are
// read by profileRows.Fill.
type profileScanner struct{}

func (profileScanner) Scan(r search.Row) (sessionprofile.Profile, error) {
	var (
		p                 sessionprofile.Profile
		uid, gid, timeout *int32
		gids              []int32
		mode              *string
		delimiters        []byte
		image             *entity.ImageID
		shm               *int64
		environ           []byte
	)
	if err := r.Scan(&p.ID, &p.Name, &uid, &gid, &gids, &p.UseSudo, &mode, &delimiters, &image, &shm, &environ,
		&p.Kernel.StartupCommand, &p.Kernel.BootstrapScript, &timeout, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return sessionprofile.Profile{}, err
	}
	p.ContainerUID, p.ContainerMainGID = intOf(uid), intOf(gid)
	p.SupplementaryGIDs = intsOf(gids)
	if mode != nil {
		m := sessionprofile.ClusterMode(*mode)
		p.ClusterMode = &m
	}
	var err error
	if p.InterpolationDelimiters, err = delimitersOf(delimiters); err != nil {
		return sessionprofile.Profile{}, err
	}
	if image != nil {
		id := image.UUID()
		p.Kernel.ImageID = &id
	}
	p.Kernel.SharedMemory = shm
	p.Kernel.Environ = environ
	p.Kernel.BatchTimeoutSeconds = intOf(timeout)
	return p, nil
}

func intOf(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func intsOf(in []int32) []int {
	out := make([]int, len(in))
	for i, v := range in {
		out[i] = int(v)
	}
	return out
}

func delimitersOf(raw []byte) ([]sessionprofile.Delimiter, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var out []sessionprofile.Delimiter
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// toProfile converts a row of GetSessionProfile. The slots and the mounts are read apart.
func toProfile(r sqlgen.SessionProfile) (sessionprofile.Profile, error) {
	p := sessionprofile.Profile{
		ID: r.ID, Name: r.Name, SupplementaryGIDs: intsOf(r.SupplementaryGids),
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.ContainerUid.Valid {
		v := int(r.ContainerUid.Int32)
		p.ContainerUID = &v
	}
	if r.ContainerMainGid.Valid {
		v := int(r.ContainerMainGid.Int32)
		p.ContainerMainGID = &v
	}
	if r.UseSudo.Valid {
		v := r.UseSudo.Bool
		p.UseSudo = &v
	}
	if r.ClusterMode.Valid {
		m := sessionprofile.ClusterMode(r.ClusterMode.String)
		p.ClusterMode = &m
	}
	var err error
	if p.InterpolationDelimiters, err = delimitersOf(r.InterpolationDelimiters); err != nil {
		return sessionprofile.Profile{}, err
	}
	if r.KernelImageID != nil {
		id := r.KernelImageID.UUID()
		p.Kernel.ImageID = &id
	}
	if r.KernelSharedMemory.Valid {
		v := r.KernelSharedMemory.Int64
		p.Kernel.SharedMemory = &v
	}
	p.Kernel.Environ = r.KernelEnviron
	if r.KernelStartupCommand.Valid {
		v := r.KernelStartupCommand.String
		p.Kernel.StartupCommand = &v
	}
	if r.KernelBootstrapScript.Valid {
		v := r.KernelBootstrapScript.String
		p.Kernel.BootstrapScript = &v
	}
	if r.KernelBatchTimeoutSeconds.Valid {
		v := int(r.KernelBatchTimeoutSeconds.Int32)
		p.Kernel.BatchTimeoutSeconds = &v
	}
	return p, nil
}
