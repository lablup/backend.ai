package entitysharestore_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
)

const invited = "ES-Recipient@Example.com"

// invite offers the target to the address. The recipient of the fixture has it in lower case,
// verified.
func (f *fixture) invite(t *testing.T, target entity.RuntimeID, address string) entityshare.EntityShare {
	t.Helper()
	got, err := f.store.Create(actorCtx(f.sharer, rbac.Superadmin), entityshare.CreateInput{
		Target: target, Recipient: entityshare.Recipient{Email: &address},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return got
}

func (f *fixture) verified(t *testing.T) {
	t.Helper()
	exec(t, f.pool, `UPDATE users SET email_verified = true WHERE id = $1`, f.recipient.UUID())
}

// state is the status, the recipient type and the address of every share, and the number of the
// edges of the permission graph.
func (f *fixture) state(t *testing.T) string {
	t.Helper()
	var got string
	err := f.pool.QueryRow(t.Context(), `SELECT (SELECT string_agg(concat_ws(' ', status, recipient_entity_type, recipient_email), ', '
		ORDER BY status, recipient_email) FROM entity_shares) || ' edges ' || (SELECT count(*) FROM entity_memberships)`).Scan(&got)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAcceptedEmailShareIsTheShareOfTheUser(t *testing.T) {
	f := newFixture(t)
	f.verified(t)
	share := f.invite(t, f.vfolder, invited)
	ctx := actorCtx(f.recipient, rbac.User)
	got, err := f.store.Accept(ctx, share.ID)
	if err != nil || got.Status != entityshare.StatusAccepted || got.RecipientEmail != nil ||
		got.Recipient == nil || *got.Recipient != f.recipient.Runtime() {
		t.Fatalf("Accept = %+v, %v", got, err)
	}
	if !f.canRead(t, f.recipient) {
		t.Fatal("the recipient does not read the accepted folder")
	}
	if _, err := f.store.Accept(ctx, share.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("second Accept = %v, want Conflict", err)
	}
	if got, err = f.store.Leave(ctx, share.ID); err != nil || got.Status != entityshare.StatusRevoked || f.canRead(t, f.recipient) {
		t.Fatalf("Leave = %+v, %v", got, err)
	}

	again := f.invite(t, f.vfolder, invited)
	if _, err := f.store.Accept(ctx, again.ID); err != nil {
		t.Fatal(err)
	}
	got, err = f.store.Revoke(actorCtx(f.sharer, rbac.Superadmin), again.ID)
	if err != nil || got.Status != entityshare.StatusRevoked || f.canRead(t, f.recipient) {
		t.Fatalf("Revoke = %+v, %v", got, err)
	}
}

func TestEmailShareIsNotFoundToAnyoneElse(t *testing.T) {
	f := newFixture(t)
	share := f.invite(t, f.vfolder, invited)
	before := f.state(t)
	refused := func(step string, user entity.UserID) {
		t.Helper()
		ctx := actorCtx(user, rbac.User)
		for name, answer := range map[string]func(context.Context, entity.EntityShareID) (entityshare.EntityShare, error){
			"accept": f.store.Accept, "reject": f.store.Reject, "leave": f.store.Leave,
		} {
			if _, err := answer(ctx, share.ID); !errors.Is(err, errcode.NotFound) {
				t.Errorf("%s: %s = %v, want NotFound", step, name, err)
			}
		}
	}
	refused("unverified", f.recipient)
	f.verified(t)
	refused("another address", f.other)
	exec(t, f.pool, `UPDATE users SET email = upper(email) WHERE id = $1`, f.recipient.UUID())
	exec(t, f.pool, `UPDATE users SET email = 'es-recipient@example.com', email_verified = true WHERE id = $1`, f.other.UUID())
	refused("two accounts, the first", f.recipient)
	refused("two accounts, the second", f.other)
	if got := f.state(t); got != before {
		t.Errorf("state = %q, want %q", got, before)
	}
}

func TestEmailShareIsRejectedWithoutARecipient(t *testing.T) {
	f := newFixture(t)
	f.verified(t)
	share := f.invite(t, f.vfolder, invited)
	ctx := actorCtx(f.recipient, rbac.User)
	got, err := f.store.Reject(ctx, share.ID)
	if err != nil || got.Status != entityshare.StatusRejected || got.Recipient != nil || got.RecipientEmail == nil {
		t.Fatalf("Reject = %+v, %v", got, err)
	}
	if f.canRead(t, f.recipient) {
		t.Fatal("the recipient reads the rejected folder")
	}
	res, err := f.store.MySearch(ctx, entityshare.MySearchInput{Sides: []entityshare.Side{entityshare.SideRecipient}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Status != entityshare.StatusRejected {
		t.Fatalf("MySearch = %+v, %v", res, err)
	}
	if _, err := f.store.Accept(ctx, share.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Accept = %v, want Conflict", err)
	}
}

func TestOffersToAnAddressInAnotherCaseAreOneShare(t *testing.T) {
	f := newFixture(t)
	first := f.invite(t, f.vfolder, invited)
	if second := f.invite(t, f.vfolder, strings.ToUpper(invited)); second.ID != first.ID {
		t.Fatalf("second offer %s, want the share %s", second.ID, first.ID)
	}
}

func TestEmailShareOfATargetTheUserHasIsAConflict(t *testing.T) {
	f := newFixture(t)
	f.verified(t)
	user := f.offer(t, nil)
	share := f.invite(t, f.vfolder, invited)
	ctx := actorCtx(f.recipient, rbac.User)
	for _, step := range []string{"a pending share", "an accepted share"} {
		before := f.state(t)
		if _, err := f.store.Accept(ctx, share.ID); !errors.Is(err, errcode.Conflict) || !strings.Contains(err.Error(), "already has a share") {
			t.Fatalf("%s: Accept = %v, want the Conflict of a share", step, err)
		}
		if got := f.state(t); got != before {
			t.Errorf("%s: state = %q, want %q", step, got, before)
		}
		if step == "a pending share" {
			if _, err := f.store.Accept(ctx, user.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := f.store.Reject(ctx, share.ID); err != nil {
		t.Fatalf("Reject: %v", err)
	}
}

func TestEmailShareOfAnOwnedTargetIsAConflict(t *testing.T) {
	f := newFixture(t)
	f.verified(t)
	share := f.invite(t, f.vfolder, invited)
	exec(t, f.pool, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
		SELECT s.id, m.id, false FROM virtual_entities s, virtual_entities m
		WHERE s.entity_type = 'project' AND s.entity_id = $1 AND m.entity_type = 'vfolder' AND m.entity_id = $2`, f.personal.UUID, f.vfolder.UUID)
	before := f.state(t)
	if _, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Accept = %v, want Conflict", err)
	}
	if got := f.state(t); got != before {
		t.Errorf("state = %q, want %q", got, before)
	}
}

// The accept of a share of an ingress whose deletion is wanted is that of a share to a user
// (TestAnIngressBeingDeletedTakesNoOffer).
func TestEmailShareOfAnIngressBeingDeletedIsAccepted(t *testing.T) {
	f := newFixture(t)
	f.verified(t)
	dep, project := f.insertDeployment(t, "ready")
	ing := f.ingressOfBackend(t, project, dep, backend{})
	share := f.invite(t, ing, invited)
	exec(t, f.pool, `UPDATE ingresses SET desired_state = 'purged' WHERE id = $1`, ing.UUID)
	got, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID)
	if err != nil || got.Status != entityshare.StatusAccepted {
		t.Fatalf("Accept = %+v, %v", got, err)
	}
}

func TestEmailShareOfAPurgedTargetIsNotFound(t *testing.T) {
	f := newFixture(t)
	f.verified(t)
	dep, _ := f.insertDeployment(t, "terminated")
	share := f.invite(t, dep, invited)
	if _, err := deploymentstoretest.New(t, f.pool).Purge(actorCtx(f.sharer, rbac.Superadmin), entity.NewID[entity.DeploymentKind](dep.UUID)); err != nil {
		t.Fatalf("Purge: %v", err)
	}
	ctx := actorCtx(f.recipient, rbac.User)
	if _, err := f.store.Accept(ctx, share.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Accept = %v, want NotFound", err)
	}
	if _, err := f.store.Reject(ctx, share.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Reject = %v, want NotFound", err)
	}
}

func TestEmailShareIsAcceptedBesideAnExpiredShareOfTheUser(t *testing.T) {
	f := newFixture(t)
	f.verified(t)
	old := f.offer(t, nil)
	exec(t, f.pool, `UPDATE entity_shares SET expires_at = now() - interval '1 hour' WHERE id = $1`, old.ID.UUID())
	share := f.invite(t, f.vfolder, invited)
	got, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID)
	if err != nil || got.ID != share.ID || got.Status != entityshare.StatusAccepted {
		t.Fatalf("Accept = %+v, %v", got, err)
	}
	var status string
	if err := f.pool.QueryRow(t.Context(), `SELECT status FROM entity_shares WHERE id = $1`, old.ID.UUID()).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != string(entityshare.StatusCanceled) || !f.canRead(t, f.recipient) {
		t.Errorf("expired share %q, read %t, want canceled and true", status, f.canRead(t, f.recipient))
	}
}

// A change of the account that commits between the decision and the write of an accept is seen
// by the write: it waits for the row of the account and decides again.
func TestEmailShareIsNotAcceptedWhenTheAccountChangesBeforeTheWrite(t *testing.T) {
	for name, change := range map[string]string{
		"email":    `UPDATE users SET email = 'changed@example.com' WHERE id = $1`,
		"verified": `UPDATE users SET email_verified = false WHERE id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.verified(t)
			share := f.invite(t, f.vfolder, invited)
			before := f.state(t)
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			hold, err := f.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
			if _, err := hold.Exec(ctx, change, f.recipient.UUID()); err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			var acceptErr error
			var done atomic.Bool
			func() {
				defer wg.Wait()
				defer func() { _ = hold.Commit(ctx) }()
				wg.Go(func() {
					defer done.Store(true)
					_, acceptErr = f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID)
				})
				for waiting := 0; waiting == 0 && !done.Load(); {
					err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
					if err != nil {
						t.Fatal(err)
					}
				}
			}()
			if !errors.Is(acceptErr, errcode.NotFound) {
				t.Fatalf("Accept = %v, want NotFound", acceptErr)
			}
			if got := f.state(t); got != before {
				t.Errorf("state = %q, want %q", got, before)
			}
		})
	}
}

// overlap runs the two writes of the share so that both have read it as pending: the row is held
// until each of them waits for a lock.
func (f *fixture) overlap(t *testing.T, id entity.EntityShareID, writes [2]func() error) [2]error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	hold, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := hold.Exec(ctx, `SELECT id FROM entity_shares WHERE id = $1 FOR UPDATE`, id.UUID()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var errs [2]error
	var done atomic.Int32
	func() {
		defer wg.Wait()
		defer func() { _ = hold.Commit(ctx) }()
		for i, write := range writes {
			wg.Go(func() {
				defer done.Add(1)
				errs[i] = write()
			})
		}
		for waiting := 0; waiting < 2 && done.Load() == 0; {
			err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
			if err != nil {
				t.Fatal(err)
			}
		}
	}()
	return errs
}

func TestEmailShareAnsweredTwiceAtOnce(t *testing.T) {
	f := newFixture(t)
	f.verified(t)
	share := f.invite(t, f.vfolder, invited)
	accept := func() error {
		_, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID)
		return err
	}
	errs := f.overlap(t, share.ID, [2]func() error{accept, accept})
	first, second := errs[0], errs[1]
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, errcode.Conflict) {
		t.Fatalf("accepts = %v, %v, want one Conflict", errs[0], errs[1])
	}
}

func TestEmailShareAcceptedAndCanceledAtOnce(t *testing.T) {
	f := newFixture(t)
	f.verified(t)
	share := f.invite(t, f.vfolder, invited)
	errs := f.overlap(t, share.ID, [2]func() error{
		func() error {
			_, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID)
			return err
		},
		func() error {
			_, err := f.store.Cancel(actorCtx(f.sharer, rbac.Superadmin), share.ID)
			return err
		},
	})
	accepted := errs[0] == nil
	if accepted == (errs[1] == nil) || !errors.Is(errors.Join(errs[0], errs[1]), errcode.Conflict) {
		t.Fatalf("accept = %v, cancel = %v, want one Conflict", errs[0], errs[1])
	}
	if f.canRead(t, f.recipient) != accepted {
		t.Errorf("accepted %t and the read of the folder differ", accepted)
	}
}
