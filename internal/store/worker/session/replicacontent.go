package workersession

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// ReplicaContents makes the content of the container of a replica an environment runs
// (`workerdeployment.ReplicaContents`), in the transaction of the caller.
type ReplicaContents struct {
	sessions   *ReplicaSessions
	components componentReader
}

// NewReplicaContents returns the content of replicas made by the rules of sessions; secrets
// decrypts the access tokens of the dependencies.
func NewReplicaContents(sessions *ReplicaSessions, secrets *secret.Pool) (*ReplicaContents, error) {
	token, err := secretcol.NewRowBound(secrets, schema.DeploymentGroupDependenciesToken)
	if err != nil {
		return nil, fmt.Errorf("worker replica contents: %w", err)
	}
	return &ReplicaContents{sessions: sessions, components: componentReader{q: sessions.q, token: token, addresses: ingressaddress.New()}}, nil
}

// CheckReplicas is that of the replica sessions.
func (c *ReplicaContents) CheckReplicas(ctx context.Context, tx pgx.Tx, in deployment.ReplicaCheck) (string, error) {
	return c.sessions.CheckReplicas(ctx, tx, in)
}

// Container returns the content of the container of a replica of the deployment, made by the
// rules of the session of a replica. The environment variables of the user and those of the
// components the deployment depends on are all secrets. It makes the user directories the mounts
// need, and answers Waiting until they are ready and every dependency has its URL and its token.
func (c *ReplicaContents) Container(ctx context.Context, tx pgx.Tx, deploymentID entity.DeploymentID, in deployment.ReplicaSession) (deployment.ContainerResult, error) {
	r := c.sessions
	s, err := r.settle(ctx, tx, in, admitContent)
	if err != nil || s.refusal != "" {
		return deployment.ContainerResult{Refusal: s.refusal}, err
	}
	main := s.plan.MainGroup()
	places, err := r.mountPlaces(ctx, tx, main.Mounts)
	if err != nil {
		return deployment.ContainerResult{}, err
	}
	directories, err := c.userDirectories(ctx, tx, in.OwnerID, places)
	if err != nil || directories.Waiting != "" {
		return directories, err
	}
	components, err := c.componentEnviron(ctx, tx, deploymentID)
	if err != nil || components.waiting != "" {
		return deployment.ContainerResult{Waiting: components.waiting, Wakes: directories.Wakes}, err
	}
	out, err := r.containerSpec(ctx, tx, containerSource{in: in, settled: s, main: main, places: places})
	if err != nil || out.Refusal != "" {
		return out, err
	}
	if len(components.environ) > 0 {
		if out.Spec.SecretEnv == nil {
			out.Spec.SecretEnv = make(map[string]string, len(components.environ))
		}
		// As in the kernels of a session, they replace the names of the user.
		maps.Copy(out.Spec.SecretEnv, components.environ)
	}
	out.Wakes = directories.Wakes
	return out, nil
}

// dependencyEnviron are the variables of the dependencies of a deployment, or why they are not
// all known.
type dependencyEnviron struct {
	environ map[string]string
	waiting string
}

// componentEnviron reads the variables of the dependencies of the deployment.
func (c *ReplicaContents) componentEnviron(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) (dependencyEnviron, error) {
	var none dependencyEnviron
	names, err := c.components.q.ListReplicaDependencies(ctx, tx, id)
	if err != nil {
		return none, fmt.Errorf("read the dependencies of the deployment: %w", err)
	}
	if len(names) == 0 {
		return none, nil
	}
	values, err := c.components.read(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return none, err
	}
	if broken := values.broken[id]; len(broken) > 0 {
		return dependencyEnviron{waiting: "the access token cannot be read of the component " + quoted(broken)}, nil
	}
	environ := values.environ[id]
	if unknown := deployment.MissingComponents(names, environ); len(unknown) > 0 {
		return dependencyEnviron{waiting: "waiting for the address and the access token of the component " + quoted(unknown)}, nil
	}
	return dependencyEnviron{environ: environ}, nil
}

func quoted(names []string) string {
	out := make([]string, len(names))
	for i, n := range slices.Sorted(slices.Values(names)) {
		out[i] = strconv.Quote(n)
	}
	return strings.Join(out, ", ")
}

// userDirectories makes the user directories of the owner in the mounts that need one, and sets
// the failed ones back to creating, as a session create does. The answer is Waiting, with the
// code and the message of a failure, until all are ready. A failure is a reason of Waiting and
// not a code of its own, so that the history merges the reasons and the backoff grows.
func (c *ReplicaContents) userDirectories(ctx context.Context, tx pgx.Tx, owner entity.UserID,
	places map[entity.VFolderID]sqlgen.ListReplicaMountPlacesRow) (deployment.ContainerResult, error) {
	var none, out deployment.ContainerResult
	var ids []uuid.UUID
	for id, p := range places {
		if p.UserDirectory {
			ids = append(ids, id.UUID())
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	q, user := c.sessions.q, owner.UUID()
	made, err := q.RecordRevisionUserDirectories(ctx, tx, sqlgen.RecordRevisionUserDirectoriesParams{UserID: user, VfolderIds: ids})
	if err != nil {
		return none, fmt.Errorf("record the user directories: %w", err)
	}
	// Read before the reset, which clears the reason of a failed one.
	rows, err := q.ListRevisionUserDirectories(ctx, tx, sqlgen.ListRevisionUserDirectoriesParams{UserID: user, VfolderIds: ids})
	if err != nil {
		return none, fmt.Errorf("read the user directories: %w", err)
	}
	reset, err := q.ResetRevisionUserDirectories(ctx, tx, sqlgen.ResetRevisionUserDirectoriesParams{
		UserID: user, VfolderIds: ids, FinalCodes: finalDirectoryCodes()})
	if err != nil {
		return none, fmt.Errorf("reset the user directories: %w", err)
	}
	changes, err := c.sessions.directoryChanges(ctx, tx, made, reset)
	if err != nil {
		return none, err
	}
	if err := c.sessions.history.Record(ctx, tx, history.Changes{States: changes}); err != nil {
		return none, err
	}
	if len(changes) > 0 {
		out.Wakes = []entity.Type{vfolder.UserDirectoryType()}
	}
	for _, row := range rows {
		switch {
		case row.State == string(vfolder.StateFailed):
			code := cmp.Or(row.ErrorCode, codeUserDirectory)
			out.Waiting = fmt.Sprintf("the user directory in the vfolder %s failed (%s)", row.VfolderID, code)
			if row.Message != "" {
				out.Waiting += ": " + row.Message
			}
			return out, nil
		case row.State == string(vfolder.StateCreating) && out.Waiting == "":
			out.Waiting = fmt.Sprintf("%s: the user directory in the vfolder %s", waitUserDirectory, row.VfolderID)
		}
	}
	return out, nil
}
