package workeragent_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/agent"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
)

const expiry = time.Hour

// seed is an image purge request: its status, the names of its images and its creation time.
type seed struct {
	status string
	names  []string
	at     time.Time
}

// addPurge inserts the request and its images with the foreign key of the agent off, since the
// test has no agent row.
func addPurge(t *testing.T, pool *pgxpool.Pool, sd seed) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO agent_image_purges (id, agent_id, status, no_prune, created_at)
			VALUES ($1, $2, $3, true, $4)`, id, uuid.Must(uuid.NewV7()), sd.status, sd.at)
		if err != nil {
			return err
		}
		for i, n := range sd.names {
			if _, err := tx.Exec(t.Context(), `INSERT INTO agent_image_purge_images (purge_id, ordinal, name) VALUES ($1, $2, $3)`, id, i, n); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPendingImagePurgesReturnsThePendingOnesOldestFirstWithTheirImagesInOrder(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeragent.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	newer := addPurge(t, pool, seed{"pending", []string{"b:1", "a:1"}, now})
	older := addPurge(t, pool, seed{"pending", []string{"c:1"}, now.Add(-time.Minute)})
	addPurge(t, pool, seed{"succeeded", []string{"d:1"}, now.Add(-2 * time.Minute)})
	reqs, err := s.PendingImagePurges(t.Context(), 10, expiry)
	if err != nil || len(reqs) != 2 || reqs[0].ID != older || reqs[1].ID != newer {
		t.Fatalf("PendingImagePurges = %+v, %v, want the two pending ones, oldest first", reqs, err)
	}
	if r := reqs[1]; !r.NoPrune || r.Expired || len(r.Images) != 2 || r.Images[0].Name != "b:1" || r.Images[1].Name != "a:1" {
		t.Fatalf("request = %+v, want the images in the order of the request", r)
	}
	if one, err := s.PendingImagePurges(t.Context(), 1, expiry); err != nil || len(one) != 1 || one[0].ID != older {
		t.Fatalf("PendingImagePurges(1) = %+v, %v, want the oldest", one, err)
	}
}

func TestAPendingRequestOlderThanTheExpiryIsExpiredByTheClockOfTheDatabase(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeragent.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	old := addPurge(t, pool, seed{"pending", []string{"a:1"}, time.Now().Add(-2 * expiry)})
	fresh := addPurge(t, pool, seed{"pending", []string{"b:1"}, time.Now()})
	reqs, err := s.PendingImagePurges(t.Context(), 10, expiry)
	if err != nil || len(reqs) != 2 || reqs[0].ID != old || !reqs[0].Expired || reqs[1].ID != fresh || reqs[1].Expired {
		t.Fatalf("PendingImagePurges = %+v, %v, want the old one expired and the fresh one not", reqs, err)
	}
}

func TestFinishImagePurgeEndsAPendingRequestOnce(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeragent.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	id := addPurge(t, pool, seed{"pending", []string{"a:1", "b:1"}, time.Now()})
	images := []agent.PurgeImage{{Name: "a:1"}, {Name: "b:1", Error: "in use"}}
	if err := s.FinishImagePurge(t.Context(), agent.PurgeAnswer{ID: id, Status: agent.PurgeFailed, Images: images}); err != nil {
		t.Fatal(err)
	}
	type row struct {
		status string
		msg    *string
		errs   []string
	}
	read := func() (r row) {
		status, msg := &r.status, &r.msg
		if err := pool.QueryRow(t.Context(), `SELECT status, error_message FROM agent_image_purges WHERE id = $1`, id).Scan(status, msg); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(t.Context(), `SELECT array_agg(coalesce(error, '') ORDER BY ordinal) FROM agent_image_purge_images WHERE purge_id = $1`, id).Scan(&r.errs); err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := read(); r.status != "failed" || len(r.errs) != 2 || r.errs[0] != "" || r.errs[1] != "in use" {
		t.Fatalf("row = %s %v, want failed with the error of the second image", r.status, r.errs)
	}
	if err := s.FinishImagePurge(t.Context(), agent.PurgeAnswer{ID: id, Status: agent.PurgeSucceeded, Message: "late"}); err != nil {
		t.Fatal(err)
	}
	if r := read(); r.status != "failed" || r.msg != nil {
		t.Fatalf("row = %s %v after a second answer, want it left as it was", r.status, r.msg)
	}
	if pending, err := s.PendingImagePurges(t.Context(), 10, expiry); err != nil || len(pending) != 0 {
		t.Fatalf("PendingImagePurges = %+v, %v, want none", pending, err)
	}
}

func TestFinishImagePurgeWithoutImagesStoresTheCutMessage(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeragent.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	id := addPurge(t, pool, seed{"pending", []string{"a:1"}, time.Now()})
	long := make([]byte, agent.MaxPurgeErrorLength+10)
	for i := range long {
		long[i] = 'x'
	}
	if err := s.FinishImagePurge(t.Context(), agent.PurgeAnswer{ID: id, Status: agent.PurgeFailed, Message: string(long)}); err != nil {
		t.Fatal(err)
	}
	var n int
	var imageErrs int
	if err := pool.QueryRow(t.Context(), `SELECT char_length(error_message) FROM agent_image_purges WHERE id = $1`, id).Scan(&n); err != nil || n != agent.MaxPurgeErrorLength {
		t.Fatalf("message length = %d, %v, want %d", n, err, agent.MaxPurgeErrorLength)
	}
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM agent_image_purge_images WHERE purge_id = $1 AND error IS NOT NULL`, id).Scan(&imageErrs); err != nil || imageErrs != 0 {
		t.Fatalf("image errors = %d, %v, want 0", imageErrs, err)
	}
}

func TestFinishImagePurgeStoresAMessageWithNULAndBadBytesAndAFullLengthOne(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeragent.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		message, imageError string
		wantLen             int
	}{
		"NUL and a bad byte": {"bad\x00 \xff message", "bad\x00 \xff error", 0},
		"full length":        {strings.Repeat("あ", agent.MaxPurgeErrorLength+5), strings.Repeat("あ", agent.MaxPurgeErrorLength+5), agent.MaxPurgeErrorLength},
	} {
		id := addPurge(t, pool, seed{"pending", []string{"a:1"}, time.Now()})
		answer := agent.PurgeAnswer{ID: id, Status: agent.PurgeFailed, Message: tc.message, Images: []agent.PurgeImage{{Name: "a:1", Error: tc.imageError}}}
		if err := s.FinishImagePurge(t.Context(), answer); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var msgLen, errLen int
		err := pool.QueryRow(t.Context(), `SELECT (SELECT char_length(error_message) FROM agent_image_purges WHERE id = $1),
			(SELECT char_length(error) FROM agent_image_purge_images WHERE purge_id = $1)`, id).Scan(&msgLen, &errLen)
		if err != nil || msgLen == 0 || errLen == 0 || (tc.wantLen != 0 && (msgLen != tc.wantLen || errLen != tc.wantLen)) {
			t.Fatalf("%s: lengths = %d, %d, %v, want stored (%d)", name, msgLen, errLen, err, tc.wantLen)
		}
	}
}
