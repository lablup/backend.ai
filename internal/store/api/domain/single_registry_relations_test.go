package domainstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
)

// partialEnv is an env whose gate decides by the bits the test sets per entity, for a test
// of one refused end.
func partialEnv(t *testing.T) (*env, fixedReader) {
	t.Helper()
	reader := fixedReader{}
	return newEnvWithReader(t, nil, reader), reader
}

func TestLinkRegistry(t *testing.T) {
	e := newEnv(t)
	d, deleted, purged := e.create(t, "d"), e.create(t, "deleted"), e.create(t, "purged")
	a := e.registry(t, "a")
	e.setLife(t, deleted.ID, lifeDeleted)
	e.setLife(t, purged.ID, lifePurged)

	got, err := e.store.Registries().Link(e.admin, rel(d, a))
	if err != nil || got != rel(d, a) {
		t.Fatalf("link = %v, %v", got, err)
	}
	e.wantRows(t, rel(d, a))

	t.Run("a pair related already is a conflict, the one of the bulk link", func(t *testing.T) {
		_, err := e.store.Registries().Link(e.admin, rel(d, a))
		wantCode(t, err, "domain_create_conflict")
		e.wantRows(t, rel(d, a))
		res, err := e.store.Registries().PartialBulkLink(e.admin, []domain.RegistryRelation{rel(d, a)})
		if err != nil || len(res.Failed) != 1 {
			t.Fatalf("bulk link = %+v, %v", res, err)
		}
		wantCode(t, res.Failed[0].Err, "domain_create_conflict")
	})
	t.Run("a soft deleted domain takes it", func(t *testing.T) {
		if _, err := e.store.Registries().Link(e.admin, rel(deleted, a)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a purge request is a conflict", func(t *testing.T) {
		_, err := e.store.Registries().Link(e.admin, rel(purged, a))
		wantCode(t, err, "domain_update_conflict")
	})
	t.Run("the domain does not exist", func(t *testing.T) {
		_, err := e.store.Registries().Link(e.admin, domain.RegistryRelation{DomainID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())), RegistryID: a})
		wantCode(t, err, "domain_create_not-found")
	})
	t.Run("the registry does not exist", func(t *testing.T) {
		_, err := e.store.Registries().Link(e.admin, domain.RegistryRelation{DomainID: d.ID, RegistryID: entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7()))})
		wantCode(t, err, "domain_create_not-found")
	})
	t.Run("a user without the permission is refused and the refusal is audited", func(t *testing.T) {
		before := len(e.audits(t))
		_, err := e.store.Registries().Link(e.user, rel(d, e.registry(t, "b")))
		wantCode(t, err, "domain_create_forbidden")
		rows := e.audits(t)[before:]
		if len(rows) != 1 || rows[0].result != audit.Refused || rows[0].kind != "relation" || rows[0].action != "link_domain_container_registry" {
			t.Fatalf("audit = %+v", rows)
		}
	})
}

func TestUnlinkRegistry(t *testing.T) {
	e := newEnv(t)
	d, purged := e.create(t, "d"), e.create(t, "purged")
	a, b := e.registry(t, "a"), e.registry(t, "b")
	e.seed(t, rel(d, a), rel(d, b), rel(purged, a))
	e.setLife(t, purged.ID, lifePurged)

	got, err := e.store.Registries().Unlink(e.admin, rel(d, a))
	if err != nil || got != rel(d, a) {
		t.Fatalf("unlink = %v, %v", got, err)
	}
	e.wantRows(t, rel(d, b), rel(purged, a))

	t.Run("a pair that is not related is not found", func(t *testing.T) {
		_, err := e.store.Registries().Unlink(e.admin, rel(d, a))
		wantCode(t, err, "domain_purge_not-found")
	})
	t.Run("a purge request is a conflict", func(t *testing.T) {
		_, err := e.store.Registries().Unlink(e.admin, rel(purged, a))
		wantCode(t, err, "domain_update_conflict")
	})
	t.Run("a user without the permission is refused", func(t *testing.T) {
		_, err := e.store.Registries().Unlink(e.user, rel(d, b))
		wantCode(t, err, "domain_purge_forbidden")
		e.wantRows(t, rel(d, b), rel(purged, a))
	})
}

// A single link needs CREATE and a single unlink SOFT_DELETE on both ends; one end alone is
// not enough.
func TestSingleRelationNeedsBothEnds(t *testing.T) {
	cases := []struct {
		name string
		perm rbac.Permission
		run  func(e *env, item domain.RegistryRelation) error
		code string
	}{
		{"link", rbac.PermissionCreate, func(e *env, item domain.RegistryRelation) error {
			_, err := e.store.Registries().Link(e.user, item)
			return err
		}, "domain_create_forbidden"},
		{"unlink", rbac.PermissionSoftDelete, func(e *env, item domain.RegistryRelation) error {
			_, err := e.store.Registries().Unlink(e.user, item)
			return err
		}, "domain_purge_forbidden"},
	}
	for _, c := range cases {
		e, reader := partialEnv(t)
		d, a, free := e.create(t, "d"), e.registry(t, "a"), e.registry(t, "free")
		e.seed(t, rel(d, a))
		item := rel(d, a)
		if c.name == "link" {
			item = rel(d, free)
		}
		end := item.RegistryID
		t.Run(c.name+": the permission on the domain only", func(t *testing.T) {
			reader[d.ID.Runtime()], reader[end.Runtime()] = c.perm, rbac.PermissionRead
			wantCode(t, c.run(e, item), c.code)
		})
		t.Run(c.name+": the permission on the registry only", func(t *testing.T) {
			reader[d.ID.Runtime()], reader[end.Runtime()] = rbac.PermissionRead, c.perm
			wantCode(t, c.run(e, item), c.code)
		})
		t.Run(c.name+": the permission on both ends", func(t *testing.T) {
			reader[d.ID.Runtime()], reader[end.Runtime()] = c.perm, c.perm
			if err := c.run(e, item); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBulkGetRegistries(t *testing.T) {
	e, reader := partialEnv(t)
	d, other := e.create(t, "d"), e.create(t, "other")
	a, b, notLinked := e.registry(t, "a"), e.registry(t, "b"), e.registry(t, "not-linked")
	e.seed(t, rel(d, a), rel(d, b), rel(other, a))
	for _, id := range []entity.RuntimeID{d.ID.Runtime(), other.ID.Runtime(), a.Runtime(), notLinked.Runtime()} {
		reader[id] = rbac.PermissionRead
	}
	// b is a registry end the user cannot read.

	before := len(e.audits(t))
	res, err := e.store.Registries().BulkGet(e.user, []domain.RegistryRelation{
		rel(d, a),         // read
		rel(d, b),         // the registry end is refused
		rel(other, a),     // read
		rel(d, notLinked), // not linked
	})
	if err != nil {
		t.Fatal(err)
	}
	wantPairs(t, "successes", res.Successes, rel(d, a), rel(other, a))
	wantFailed(t, res.Failed,
		failure{rel(d, b), "domain_read_forbidden"},
		failure{rel(d, notLinked), "domain_read_not-found"})
	if got := len(e.audits(t)); got != before {
		t.Errorf("a read wrote %d audit rows", got-before)
	}

	_, err = e.store.Registries().BulkGet(e.admin, nil)
	wantCode(t, err, "domain_read_bad-request")
	_, err = e.store.Registries().BulkGet(e.admin, []domain.RegistryRelation{rel(d, a), rel(d, a)})
	wantCode(t, err, "domain_read_bad-request")
}
