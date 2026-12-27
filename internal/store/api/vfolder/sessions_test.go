package vfolderstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// provision gives the entity its permission graph node, owned and governed by the scope.
func (w world) provision(t *testing.T, id, scope entity.RuntimeID) {
	t.Helper()
	tx, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{scope}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// mountedSession makes a session of the project that mounts the vfolder, with the graph node a
// read of the session needs. The foreign keys are off while the rows are inserted.
func (w world) mountedSession(t *testing.T, id entity.VFolderID, project entity.ProjectID) entity.SessionID {
	t.Helper()
	sid, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error {
		for _, st := range []struct {
			sql  string
			args []any
		}{
			{`SET LOCAL session_replication_role = replica`, nil},
			{`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			  VALUES ($1, 's-'||$1::uuid::text, 'interactive', 0, 1, $2, $3, 'running', 'strict', '{}', 'running', now(), now())`, []any{sid, uuid.Must(uuid.NewV7()), project.UUID()}},
			{`INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES ($1, $2, 'main', 1)`, []any{group, sid}},
			{`INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm) VALUES ($1, $2, '.', '/home/work/data', 'rw')`, []any{group, id.UUID()}},
		} {
			if _, err := tx.Exec(t.Context(), st.sql, st.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s := entity.NewID[entity.SessionKind](sid)
	w.provision(t, s.Runtime(), project.Runtime())
	return s
}

// grantRead gives the user a role of the scope that holds READ on the subject types.
func (w world) grantRead(t *testing.T, user entity.UserID, scope entity.RuntimeID, subjects ...entity.Type) {
	t.Helper()
	var role uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+suffix(), string(scope.Type), scope.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	for _, subject := range subjects {
		w.exec(t, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, string(subject), int16(rbac.PermissionRead))
	}
	w.exec(t, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role)
}

func TestListSessionsFollowsTheReadOfTheVFolderAndOfEachSession(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	other := w.addProject(t, "general", nil)
	id := w.readyVFolder(t, w.project, vol)
	w.provision(t, id.Runtime(), w.project.Runtime())
	visible := w.mountedSession(t, id, w.project)
	w.mountedSession(t, id, other)

	// A superadmin reads every session that mounts the vfolder.
	res, err := s.ListSessions(w.admin, id, session.SearchInput{})
	if err != nil || len(res.Items) != 2 || res.Total != 2 {
		t.Fatalf("superadmin ListSessions = %+v, %v; want both sessions", res, err)
	}

	// Without the READ of the vfolder the list is Forbidden.
	user := w.addUser(t)
	if _, err := s.ListSessions(userCtx(user), id, session.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("ListSessions without READ of the vfolder = %v, want Forbidden", err)
	}

	// With the READ of the vfolder and of the sessions of one project only that session is listed.
	w.grantRead(t, user, w.project.Runtime(), vfolder.Type(), session.Type())
	res, err = s.ListSessions(userCtx(user), id, session.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != visible || res.Total != 1 {
		t.Fatalf("ListSessions of the one readable session = %+v, %v", res, err)
	}
}

// The list holds the sessions of the vfolder that Gate.Bulk allows the user, over every page.
func TestVFolderSessionsAreThoseTheBulkDecisionAllows(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	_, vol := w.addGroup(t)
	listed := w.readyVFolder(t, w.project, vol)
	other := w.readyVFolder(t, w.project, vol)
	w.provision(t, listed.Runtime(), w.project.Runtime())
	w.provision(t, other.Runtime(), w.project.Runtime())
	sessionstoretest.ListContrast{
		Op:      vfolder.ListSessionsOperation(),
		Parents: []entity.RuntimeID{listed.Runtime()},
		NewSession: func(_ int, project entity.ProjectID) entity.SessionID {
			return w.mountedSession(t, listed, project)
		},
		NewOtherSession: func(project entity.ProjectID) { w.mountedSession(t, other, project) },
		List: func(pool *pgxpool.Pool) sessionstoretest.PageList {
			store := newStore(t, pool)
			return func(ctx context.Context, page query.Page) ([]sessionstoretest.ListedPage, error) {
				res, err := store.ListSessions(ctx, listed, session.SearchInput{Page: page})
				out := sessionstoretest.ListedPage{Total: res.Total}
				for _, s := range res.Items {
					out.IDs = append(out.IDs, s.ID)
				}
				return []sessionstoretest.ListedPage{out}, err
			}
		},
	}.Run(sessionstoretest.NewFixture(t, pool))
}
