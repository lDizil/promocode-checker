package postgres

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
)

func TestPromoFeedbackConstraintsAndOnDeleteSetNull(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Feedback Constraint Shop")
	offer := db.promo(t, merchant, "FBCONSTR", "food", "published")

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	sess, err := db.store.CreateGuestSession(db.ctx, testHash("fb-constr-guest"), now, now.Add(24*time.Hour))
	require.NoError(t, err)

	cases := []struct {
		name       string
		sql        string
		args       []any
		constraint string
		sqlState   string
	}{
		{
			name:       "worked with reason rejected",
			sql:        `INSERT INTO promo_feedback (promo_code_id, guest_session_id, verdict, reason) VALUES ($1, $2, 'worked', 'expired')`,
			args:       []any{offer, sess.ID},
			constraint: "promo_feedback_verdict_reason",
			sqlState:   "23514",
		},
		{
			name:       "worked with comment rejected",
			sql:        `INSERT INTO promo_feedback (promo_code_id, guest_session_id, verdict, comment) VALUES ($1, $2, 'worked', 'note')`,
			args:       []any{offer, sess.ID},
			constraint: "promo_feedback_verdict_reason",
			sqlState:   "23514",
		},
		{
			name:       "failed without reason rejected",
			sql:        `INSERT INTO promo_feedback (promo_code_id, guest_session_id, verdict) VALUES ($1, $2, 'failed')`,
			args:       []any{offer, sess.ID},
			constraint: "promo_feedback_verdict_reason",
			sqlState:   "23514",
		},
		{
			name:       "failed with non-other reason and comment rejected",
			sql:        `INSERT INTO promo_feedback (promo_code_id, guest_session_id, verdict, reason, comment) VALUES ($1, $2, 'failed', 'min_order', 'too high')`,
			args:       []any{offer, sess.ID},
			constraint: "promo_feedback_verdict_reason",
			sqlState:   "23514",
		},
		{
			name:       "unsupported reason rejected",
			sql:        `INSERT INTO promo_feedback (promo_code_id, guest_session_id, verdict, reason) VALUES ($1, $2, 'failed', 'bogus')`,
			args:       []any{offer, sess.ID},
			constraint: "promo_feedback_reason_check",
			sqlState:   "23514",
		},
		{
			name:       "comment over 200 chars rejected",
			sql:        `INSERT INTO promo_feedback (promo_code_id, guest_session_id, verdict, reason, comment) VALUES ($1, $2, 'failed', 'other', $3)`,
			args:       []any{offer, sess.ID, strings.Repeat("а", 201)},
			constraint: "promo_feedback_comment_check",
			sqlState:   "23514",
		},
		{
			name:       "updated_at before created_at rejected",
			sql:        `INSERT INTO promo_feedback (promo_code_id, guest_session_id, verdict, created_at, updated_at) VALUES ($1, $2, 'worked', $3, $4)`,
			args:       []any{offer, sess.ID, now, now.Add(-time.Minute)},
			constraint: "promo_feedback_updated_after_created",
			sqlState:   "23514",
		},
		{
			name:       "year 10000 created_at rejected",
			sql:        `INSERT INTO promo_feedback (promo_code_id, guest_session_id, verdict, created_at, updated_at) VALUES ($1, $2, 'worked', '10000-01-01T00:00:00Z', '10000-01-01T00:00:00Z')`,
			args:       []any{offer, sess.ID},
			constraint: "promo_feedback_created_at_valid_range",
			sqlState:   "23514",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withSavepoint(t, db, func(tx pgx.Tx) {
				_, execErr := tx.Exec(db.ctx, tc.sql, tc.args...)
				assertPgConstraint(t, execErr, tc.sqlState, tc.constraint)
			})
		})
	}

	// Verify unique index (promo_code_id, guest_session_id) and ON DELETE SET NULL when GC deletes expired session.
	expiredNow := now.Add(-100 * 24 * time.Hour)
	expSess, err := db.store.CreateGuestSession(db.ctx, testHash("fb-exp-guest"), expiredNow, expiredNow.Add(30*24*time.Hour))
	require.NoError(t, err)

	_, err = db.store.UpsertOfferFeedback(db.ctx, catalog.SubmitFeedbackParams{
		OfferID:        offer,
		GuestSessionID: &expSess.ID,
		Input:          catalog.FeedbackInput{Verdict: catalog.FeedbackVerdictWorked},
	})
	require.NoError(t, err)

	deleted, err := db.store.DeleteExpiredGuestSessions(db.ctx, now.Add(-30*24*time.Hour), 10)
	require.NoError(t, err)
	assert.Equal(t, int64(1), deleted)

	var remainingGuest *uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT guest_session_id FROM promo_feedback WHERE promo_code_id = $1`, offer).Scan(&remainingGuest))
	assert.Nil(t, remainingGuest)
}

func TestOfferFeedbackUpsertScoringAndVisibility(t *testing.T) {
	db := openCatalogTest(t)
	m := db.merchantWithMeta(t, "Feedback Shop", "food", true, "https://fb.example")
	oCrowd := db.offer(t, offerSeed{
		merchantID: m, offerType: "promo_code", title: "Крауд код", code: new("CROWD1"),
		category: "food", benefitKind: "percent", benefitValue: new("10"),
		sourceKind: new("user_submission"), lifecycle: "active",
	})
	oEnded := db.offer(t, offerSeed{
		merchantID: m, offerType: "promo_code", title: "Завершён", code: new("ENDED1"),
		category: "food", benefitKind: "percent", benefitValue: new("10"),
		lifecycle: "ended", endedAt: new(time.Now().UTC().Add(-time.Hour)),
	})
	oHidden := db.offer(t, offerSeed{
		merchantID: m, offerType: "promo_code", title: "Скрыт", code: new("HIDDEN1"),
		category: "food", benefitKind: "percent", benefitValue: new("10"),
		lifecycle: "active",
	})
	db.flag(t, "promo_code", &oHidden, "visible", false)

	// Ended -> ErrOfferEnded; hidden/unknown -> ErrNotFound without creating guest sessions.
	require.ErrorIs(t, db.store.CheckOfferForFeedback(db.ctx, oEnded), catalog.ErrOfferEnded)
	require.ErrorIs(t, db.store.CheckOfferForFeedback(db.ctx, oHidden), catalog.ErrNotFound)
	require.ErrorIs(t, db.store.CheckOfferForFeedback(db.ctx, uuid.New()), catalog.ErrNotFound)

	now := time.Now().UTC()
	_, err := db.store.UpsertOfferFeedback(db.ctx, catalog.SubmitFeedbackParams{
		OfferID:  oEnded,
		NewGuest: &catalog.NewGuestSessionParams{TokenHash: testHash("orphan-ended"), Now: now, ExpiresAt: now.Add(time.Hour)},
		Input:    catalog.FeedbackInput{Verdict: catalog.FeedbackVerdictWorked},
	})
	require.ErrorIs(t, err, catalog.ErrOfferEnded)

	var sessCount int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM guest_sessions`).Scan(&sessCount))
	assert.Zero(t, sessCount)

	// 1. Lazy guest session creation + first worked vote updates crowd metadata and score.
	res1, err := db.store.UpsertOfferFeedback(db.ctx, catalog.SubmitFeedbackParams{
		OfferID:  oCrowd,
		NewGuest: &catalog.NewGuestSessionParams{TokenHash: testHash("lazy-guest-1"), Now: now, ExpiresAt: now.Add(24 * time.Hour)},
		Input:    catalog.FeedbackInput{Verdict: catalog.FeedbackVerdictWorked},
	})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, res1.Score, int32(40))

	gotOffer, err := db.store.GetOffer(db.ctx, oCrowd)
	require.NoError(t, err)
	require.NotNil(t, gotOffer.Verification.Score)
	assert.Equal(t, res1.Score, *gotOffer.Verification.Score)
	require.NotNil(t, gotOffer.Verification.Method)
	assert.Equal(t, "crowd", *gotOffer.Verification.Method)
	assert.NotNil(t, gotOffer.Verification.LastCheckedAt)
	assert.Equal(t, int32(1), gotOffer.Verification.Success7d)
	assert.Equal(t, int32(0), gotOffer.Verification.Fail7d)

	// 2. Same guest changes vote ("Изменить"): upsert updates counts without inflating total votes.
	sess1, err := db.store.GetGuestSessionByTokenHash(db.ctx, testHash("lazy-guest-1"), now)
	require.NoError(t, err)

	reasonMinOrder := catalog.FailReasonMinOrder
	res2, err := db.store.UpsertOfferFeedback(db.ctx, catalog.SubmitFeedbackParams{
		OfferID:        oCrowd,
		GuestSessionID: &sess1.ID,
		Input:          catalog.FeedbackInput{Verdict: catalog.FeedbackVerdictFailed, Reason: &reasonMinOrder},
	})
	require.NoError(t, err)
	assert.Less(t, res2.Score, int32(40))

	gotAfterChange, err := db.store.GetOffer(db.ctx, oCrowd)
	require.NoError(t, err)
	assert.Equal(t, int32(0), gotAfterChange.Verification.Success7d)
	assert.Equal(t, int32(1), gotAfterChange.Verification.Fail7d)
	assert.Equal(t, []catalog.FailReasonStat{{Reason: string(catalog.FailReasonMinOrder), Count: 1}}, gotAfterChange.FailReasons)

	// 3. Seed an 8-day-old fail row (outside 7d window) + two more fresh fails -> 3 fails in 7d, 100% fail -> <40, 8d row ignored.
	oldGuest, err := db.store.CreateGuestSession(db.ctx, testHash("old-guest"), now, now.Add(24*time.Hour))
	require.NoError(t, err)
	db.exec(t, `
		INSERT INTO promo_feedback (promo_code_id, guest_session_id, verdict, reason, created_at, updated_at)
		VALUES ($1, $2, 'failed', 'expired', now() - interval '8 days', now() - interval '8 days')
	`, oCrowd, oldGuest.ID)

	reasonExpired := catalog.FailReasonExpired
	for _, seed := range []string{"g-2", "g-3"} {
		_, upErr := db.store.UpsertOfferFeedback(db.ctx, catalog.SubmitFeedbackParams{
			OfferID:  oCrowd,
			NewGuest: &catalog.NewGuestSessionParams{TokenHash: testHash(seed), Now: now, ExpiresAt: now.Add(24 * time.Hour)},
			Input:    catalog.FeedbackInput{Verdict: catalog.FeedbackVerdictFailed, Reason: &reasonExpired},
		})
		require.NoError(t, upErr)
	}

	gotAfter3Fails, err := db.store.GetOffer(db.ctx, oCrowd)
	require.NoError(t, err)
	assert.Equal(t, int32(0), gotAfter3Fails.Verification.Success7d)
	assert.Equal(t, int32(3), gotAfter3Fails.Verification.Fail7d)
	assert.Equal(t, []catalog.FailReasonStat{
		{Reason: string(catalog.FailReasonExpired), Count: 2},
		{Reason: string(catalog.FailReasonMinOrder), Count: 1},
	}, gotAfter3Fails.FailReasons)
	require.NotNil(t, gotAfter3Fails.Verification.Score)
	assert.Less(t, *gotAfter3Fails.Verification.Score, int32(40))

	// 4. Manual applied check preserves manual method/date and inconclusive never replaces it.
	oManual := db.offer(t, offerSeed{
		merchantID: m, offerType: "promo_code", title: "Ручной код", code: new("MANUAL1"),
		category: "food", benefitKind: "percent", benefitValue: new("15"), lifecycle: "active",
	})
	db.exec(t, `UPDATE promo_codes SET terms_updated_at = now() - interval '2 hours' WHERE id = $1`, oManual)
	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1, 'manual', 'applied', '{}'::jsonb, now() - interval '50 minutes', now() - interval '40 minutes'),
		       ($1, 'manual', 'inconclusive', '{}'::jsonb, now() - interval '20 minutes', now() - interval '10 minutes')
	`, oManual)

	resManual, err := db.store.UpsertOfferFeedback(db.ctx, catalog.SubmitFeedbackParams{
		OfferID:        oManual,
		GuestSessionID: &sess1.ID,
		Input:          catalog.FeedbackInput{Verdict: catalog.FeedbackVerdictWorked},
	})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, resManual.Score, int32(70))

	gotManual, err := db.store.GetOffer(db.ctx, oManual)
	require.NoError(t, err)
	require.NotNil(t, gotManual.Verification.Method)
	assert.Equal(t, "manual", *gotManual.Verification.Method)
	require.NotNil(t, gotManual.Verification.CheckStatus)
	assert.Equal(t, "applied", *gotManual.Verification.CheckStatus)
}

func TestOfferFeedbackConcurrentVotesWithPool(t *testing.T) {
	pool := openIsolatedAdminPool(t)
	store := NewCatalog(pool)

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	var merchantID, offerID uuid.UUID
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO merchants (name, site_url) VALUES ('Concurrent Feedback Shop', 'https://cf.example') RETURNING id`).Scan(&merchantID))
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO promo_codes (merchant_id, offer_type, title, code, category, publication_status, benefit_kind, lifecycle)
		VALUES ($1, 'promo_code', 'Concurrent', 'CONC10', 'food', 'published', 'free_shipping', 'active') RETURNING id
	`, merchantID).Scan(&offerID))

	const workers = 6
	start := make(chan struct{})
	errs := make([]error, workers)
	var wg sync.WaitGroup
	now := time.Now().UTC()

	for i := range workers {
		wg.Go(func() {
			<-start
			input := catalog.FeedbackInput{Verdict: catalog.FeedbackVerdictWorked}
			if i%2 == 1 {
				r := catalog.FailReasonExpired
				input = catalog.FeedbackInput{Verdict: catalog.FeedbackVerdictFailed, Reason: &r}
			}
			_, errs[i] = store.UpsertOfferFeedback(ctx, catalog.SubmitFeedbackParams{
				OfferID:  offerID,
				NewGuest: &catalog.NewGuestSessionParams{TokenHash: testHash(fmt.Sprintf("conc-%d", i)), Now: now, ExpiresAt: now.Add(time.Hour)},
				Input:    input,
			})
		})
	}
	close(start)
	wg.Wait()

	for i := range workers {
		require.NoError(t, errs[i])
	}

	got, err := store.GetOffer(ctx, offerID)
	require.NoError(t, err)
	assert.Equal(t, int32(3), got.Verification.Success7d)
	assert.Equal(t, int32(3), got.Verification.Fail7d)
	assert.Equal(t, []catalog.FailReasonStat{{Reason: string(catalog.FailReasonExpired), Count: 3}}, got.FailReasons)
	require.NotNil(t, got.Verification.Score)
}
