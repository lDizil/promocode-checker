package postgres

import (
	"context"
	"crypto/sha256"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/guest"
)

func testHash(seed string) []byte {
	sum := sha256.Sum256([]byte(seed))
	return sum[:]
}

func TestGuestSessionStoreCRUDTouchRotateAndCleanup(t *testing.T) {
	db := openCatalogTest(t)

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	expires := now.Add(90 * 24 * time.Hour)
	h0 := testHash("token-0")
	h1 := testHash("token-1")

	created, err := db.store.CreateGuestSession(db.ctx, h0, now, expires)
	require.NoError(t, err)
	assert.NotEqual(t, uuid.Nil, created.ID)
	assert.Equal(t, now, created.CreatedAt)
	assert.Equal(t, now, created.LastSeenAt)
	assert.Equal(t, now, created.TokenRotatedAt)
	assert.Equal(t, expires, created.ExpiresAt)
	assert.Nil(t, created.PrevTokenExpiresAt)

	got, err := db.store.GetGuestSessionByTokenHash(db.ctx, h0, now.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, created.ID, got.ID)
	assert.False(t, got.MatchedPrev)

	_, err = db.store.GetGuestSessionByTokenHash(db.ctx, testHash("missing"), now)
	require.ErrorIs(t, err, guest.ErrSessionNotFound)

	// Expired session is not returned.
	_, err = db.store.GetGuestSessionByTokenHash(db.ctx, h0, expires)
	require.ErrorIs(t, err, guest.ErrSessionNotFound)

	// TouchGuestSession is monotonic (does not regress last_seen_at or expires_at).
	touched, err := db.store.TouchGuestSession(db.ctx, created.ID, now.Add(2*time.Hour), expires.Add(2*time.Hour), false)
	require.NoError(t, err)
	assert.Equal(t, now.Add(2*time.Hour), touched.LastSeenAt)
	assert.Equal(t, expires.Add(2*time.Hour), touched.ExpiresAt)

	nonRegressing, err := db.store.TouchGuestSession(db.ctx, created.ID, now.Add(time.Hour), expires, false)
	require.NoError(t, err)
	assert.Equal(t, now.Add(2*time.Hour), nonRegressing.LastSeenAt)
	assert.Equal(t, expires.Add(2*time.Hour), nonRegressing.ExpiresAt)

	// Rotate token and verify prev_token_hash grace lookup + expiration + clearPrev.
	rotAt := now.Add(30 * 24 * time.Hour)
	prevExp := rotAt.Add(60 * time.Second)
	rotExp := rotAt.Add(90 * 24 * time.Hour)
	rotated, err := db.store.RotateGuestSessionToken(db.ctx, created.ID, h0, h1, rotAt, prevExp, rotExp)
	require.NoError(t, err)
	require.NotNil(t, rotated.PrevTokenExpiresAt)
	assert.Equal(t, prevExp, *rotated.PrevTokenExpiresAt)

	// Stale currentHash fails with ErrSessionNotFound.
	_, err = db.store.RotateGuestSessionToken(db.ctx, created.ID, h0, testHash("token-2"), rotAt, prevExp, rotExp)
	require.ErrorIs(t, err, guest.ErrSessionNotFound)

	// Old hash works during grace window with MatchedPrev = true.
	byPrev, err := db.store.GetGuestSessionByTokenHash(db.ctx, h0, rotAt.Add(30*time.Second))
	require.NoError(t, err)
	assert.Equal(t, created.ID, byPrev.ID)
	assert.True(t, byPrev.MatchedPrev)

	// Old hash stops working once grace window ends.
	_, err = db.store.GetGuestSessionByTokenHash(db.ctx, h0, prevExp)
	require.ErrorIs(t, err, guest.ErrSessionNotFound)

	// New hash works with MatchedPrev = false; clearPrev clears prev_token_hash once expired.
	byNew, err := db.store.GetGuestSessionByTokenHash(db.ctx, h1, prevExp)
	require.NoError(t, err)
	assert.False(t, byNew.MatchedPrev)

	cleared, err := db.store.TouchGuestSession(db.ctx, created.ID, prevExp, byNew.ExpiresAt, true)
	require.NoError(t, err)
	assert.Nil(t, cleared.PrevTokenExpiresAt)

	var prevIsNull bool
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT prev_token_hash IS NULL FROM guest_sessions WHERE id = $1`, created.ID).Scan(&prevIsNull))
	assert.True(t, prevIsNull)

	// Missing ID on TouchGuestSession maps pgx.ErrNoRows -> ErrSessionNotFound.
	_, err = db.store.TouchGuestSession(db.ctx, uuid.Nil, prevExp, rotExp, false)
	require.ErrorIs(t, err, guest.ErrSessionNotFound)
}

func TestGuestSessionsConstraints(t *testing.T) {
	db := openCatalogTest(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	expires := now.Add(24 * time.Hour)
	h0 := testHash("constraint-0")
	h1 := testHash("constraint-1")

	cases := []struct {
		name       string
		query      string
		args       []any
		constraint string
		sqlState   string
	}{
		{
			name:       "token_hash length != 32",
			query:      `INSERT INTO guest_sessions (token_hash, created_at, last_seen_at, token_rotated_at, expires_at) VALUES ($1, $2, $2, $2, $3)`,
			args:       []any{[]byte{1, 2, 3}, now, expires},
			constraint: "guest_sessions_token_hash_len",
			sqlState:   "23514",
		},
		{
			name:       "prev_token_hash length != 32",
			query:      `INSERT INTO guest_sessions (token_hash, prev_token_hash, prev_token_expires_at, created_at, last_seen_at, token_rotated_at, expires_at) VALUES ($1, $2, $3, $3, $3, $3, $4)`,
			args:       []any{h0, []byte{1, 2, 3}, now, expires},
			constraint: "guest_sessions_prev_token_hash_len",
			sqlState:   "23514",
		},
		{
			name:       "prev_token_hash without prev_token_expires_at",
			query:      `INSERT INTO guest_sessions (token_hash, prev_token_hash, created_at, last_seen_at, token_rotated_at, expires_at) VALUES ($1, $2, $3, $3, $3, $4)`,
			args:       []any{h0, h1, now, expires},
			constraint: "guest_sessions_prev_token_pair",
			sqlState:   "23514",
		},
		{
			name:       "prev_token_hash equals token_hash",
			query:      `INSERT INTO guest_sessions (token_hash, prev_token_hash, prev_token_expires_at, created_at, last_seen_at, token_rotated_at, expires_at) VALUES ($1, $1, $2, $2, $2, $2, $3)`,
			args:       []any{h0, now, expires},
			constraint: "guest_sessions_prev_token_distinct",
			sqlState:   "23514",
		},
		{
			name:       "expires_at <= created_at",
			query:      `INSERT INTO guest_sessions (token_hash, created_at, last_seen_at, token_rotated_at, expires_at) VALUES ($1, $2, $2, $2, $2)`,
			args:       []any{h0, now},
			constraint: "guest_sessions_expires_after_created",
			sqlState:   "23514",
		},
		{
			name:       "infinity expires_at rejected",
			query:      `INSERT INTO guest_sessions (token_hash, created_at, last_seen_at, token_rotated_at, expires_at) VALUES ($1, $2, $2, $2, 'infinity')`,
			args:       []any{h0, now},
			constraint: "guest_sessions_expires_at_valid_range",
			sqlState:   "23514",
		},
		{
			name:       "year 10000 created_at rejected",
			query:      `INSERT INTO guest_sessions (token_hash, created_at, last_seen_at, token_rotated_at, expires_at) VALUES ($1, '10000-01-01T00:00:00Z', $2, $2, '10000-01-02T00:00:00Z')`,
			args:       []any{h0, now},
			constraint: "guest_sessions_created_at_valid_range",
			sqlState:   "23514",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withSavepoint(t, db, func(tx pgx.Tx) {
				_, err := tx.Exec(db.ctx, tc.query, tc.args...)
				assertPgConstraint(t, err, tc.sqlState, tc.constraint)
			})
		})
	}
}

func TestGuestSessionDeleteExpiredAndOnDeleteSetNull(t *testing.T) {
	db := openCatalogTest(t)

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	oldCreated := now.Add(-120 * 24 * time.Hour)
	expiredAt1 := now.Add(-35 * 24 * time.Hour)
	expiredAt2 := now.Add(-31 * 24 * time.Hour)
	recentExpired := now.Add(-5 * 24 * time.Hour)
	activeExpires := now.Add(60 * 24 * time.Hour)

	exp1, err := db.store.CreateGuestSession(db.ctx, testHash("exp-1"), oldCreated, expiredAt1)
	require.NoError(t, err)
	exp2, err := db.store.CreateGuestSession(db.ctx, testHash("exp-2"), oldCreated, expiredAt2)
	require.NoError(t, err)
	recentExp, err := db.store.CreateGuestSession(db.ctx, testHash("recent-exp"), oldCreated, recentExpired)
	require.NoError(t, err)
	active, err := db.store.CreateGuestSession(db.ctx, testHash("active"), now, activeExpires)
	require.NoError(t, err)

	merchant := db.merchant(t, "Guest Shop")
	var promoID, checkID uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_codes (merchant_id, code, category, publication_status, benefit_kind, submitted_by_guest_session_id)
		VALUES ($1, 'GUEST10', 'groceries', 'published', 'free_shipping', $2) RETURNING id
	`, merchant, exp1.ID).Scan(&promoID))
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at, guest_session_id)
		VALUES ($1, 'manual', 'applied', '{}', now() - interval '1 hour', now(), $2) RETURNING id
	`, promoID, exp1.ID).Scan(&checkID))

	cutoff := now.Add(-30 * 24 * time.Hour)
	// Batch limit = 1 deletes only the oldest expired row first (exp1).
	deleted, err := db.store.DeleteExpiredGuestSessions(db.ctx, cutoff, 1)
	require.NoError(t, err)
	assert.Equal(t, int64(1), deleted)

	// Next batch deletes exp2.
	deleted, err = db.store.DeleteExpiredGuestSessions(db.ctx, cutoff, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(1), deleted)

	// No more rows below cutoff.
	deleted, err = db.store.DeleteExpiredGuestSessions(db.ctx, cutoff, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(0), deleted)

	// recentExp and active remain in guest_sessions; exp1 and exp2 are deleted.
	var remaining int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM guest_sessions`).Scan(&remaining))
	assert.Equal(t, 2, remaining)

	var gotRecent, gotActive bool
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT EXISTS (SELECT 1 FROM guest_sessions WHERE id = $1)`, recentExp.ID).Scan(&gotRecent))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT EXISTS (SELECT 1 FROM guest_sessions WHERE id = $1)`, active.ID).Scan(&gotActive))
	assert.True(t, gotRecent)
	assert.True(t, gotActive)

	// promo_codes and promo_checks rows remain with NULL guest_session references (ON DELETE SET NULL).
	var promoGuest, checkGuest *uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT submitted_by_guest_session_id FROM promo_codes WHERE id = $1`, promoID).Scan(&promoGuest))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT guest_session_id FROM promo_checks WHERE id = $1`, checkID).Scan(&checkGuest))
	assert.Nil(t, promoGuest)
	assert.Nil(t, checkGuest)
	_ = exp2
}

func TestGuestSessionConcurrentRotationWithPool(t *testing.T) {
	pool := openIsolatedAdminPool(t)
	store := NewCatalog(pool)

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	// Seed a session created 31 days ago so both concurrent Resolve calls trigger rotation.
	t0 := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	now := t0.Add(31 * 24 * time.Hour)

	const rawToken = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" // 43 * 'A' = 32 zero bytes
	require.True(t, guest.ValidateRawToken(rawToken))
	hash := guest.HashToken(rawToken)

	created, err := store.CreateGuestSession(ctx, hash[:], t0, t0.Add(90*24*time.Hour))
	require.NoError(t, err)

	svc, err := guest.NewService(store, guest.Config{
		SessionTTL:    90 * 24 * time.Hour,
		TouchInterval: time.Hour,
		RenewAfter:    15 * 24 * time.Hour,
		RotateAfter:   30 * 24 * time.Hour,
		RotateGrace:   60 * time.Second,
		Now:           func() time.Time { return now },
	})
	require.NoError(t, err)

	start := make(chan struct{})
	const workers = 2
	results := make([]guest.ResolveResult, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup

	for i := range workers {
		wg.Go(func() {
			<-start
			results[i], errs[i] = svc.Resolve(ctx, rawToken)
		})
	}
	close(start)
	wg.Wait()

	for i := range workers {
		require.NoError(t, errs[i])
		assert.Equal(t, created.ID, results[i].Session.ID)
	}

	var rotatedCount, prevMatchedCount int
	for i := range workers {
		switch results[i].CookieAction {
		case guest.CookieActionSet:
			rotatedCount++
			assert.True(t, guest.ValidateRawToken(results[i].RawToken))
			assert.NotEqual(t, rawToken, results[i].RawToken)
		case guest.CookieActionNone:
			prevMatchedCount++
		case guest.CookieActionClear:
			t.Fatalf("unexpected CookieActionClear during concurrent rotation")
		}
	}
	assert.Equal(t, 1, rotatedCount, "exactly one concurrent request must rotate")
	assert.Equal(t, 1, prevMatchedCount, "the losing concurrent request must resolve via prev_token_hash")

	var rowCount int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM guest_sessions WHERE id = $1`, created.ID).Scan(&rowCount))
	assert.Equal(t, 1, rowCount)
}
