package guest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type repoStub struct {
	deleteFn func(ctx context.Context, cutoff time.Time, batchLimit int32) (int64, error)
	rotateFn func(ctx context.Context, id uuid.UUID, currentHash, newHash []byte, now, gotPrevExp, gotExp time.Time) (Session, error)
	touchFn  func(ctx context.Context, id uuid.UUID, now, expiresAt time.Time, clearPrev bool) (Session, error)
	getFn    func(ctx context.Context, tokenHash []byte, now time.Time) (Session, error)
	createFn func(ctx context.Context, tokenHash []byte, now, expiresAt time.Time) (Session, error)
}

func (s repoStub) DeleteExpiredGuestSessions(ctx context.Context, cutoff time.Time, batchLimit int32) (int64, error) {
	return s.deleteFn(ctx, cutoff, batchLimit)
}

func (s repoStub) RotateGuestSessionToken(
	ctx context.Context,
	id uuid.UUID,
	currentHash, newHash []byte,
	now, gotPrevExp, gotExp time.Time,
) (Session, error) {
	return s.rotateFn(ctx, id, currentHash, newHash, now, gotPrevExp, gotExp)
}

func (s repoStub) TouchGuestSession(ctx context.Context, id uuid.UUID, now, expiresAt time.Time, clearPrev bool) (Session, error) {
	return s.touchFn(ctx, id, now, expiresAt, clearPrev)
}

func (s repoStub) GetGuestSessionByTokenHash(ctx context.Context, tokenHash []byte, now time.Time) (Session, error) {
	return s.getFn(ctx, tokenHash, now)
}

func (s repoStub) CreateGuestSession(ctx context.Context, tokenHash []byte, now, expiresAt time.Time) (Session, error) {
	return s.createFn(ctx, tokenHash, now, expiresAt)
}

func defaultTestConfig(nowFn func() time.Time) Config {
	return Config{
		SessionTTL:    90 * 24 * time.Hour,
		TouchInterval: time.Hour,
		RenewAfter:    15 * 24 * time.Hour,
		RotateAfter:   30 * 24 * time.Hour,
		RotateGrace:   60 * time.Second,
		Now:           nowFn,
	}
}

func TestValidateRawTokenAndHashToken(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	svc, err := NewService(repoStub{
		createFn: func(_ context.Context, tokenHash []byte, gotNow, gotExpires time.Time) (Session, error) {
			assert.Len(t, tokenHash, 32)
			assert.Equal(t, now, gotNow)
			assert.Equal(t, now.Add(90*24*time.Hour), gotExpires)
			return Session{
				ID:             uuid.New(),
				CreatedAt:      gotNow,
				LastSeenAt:     gotNow,
				TokenRotatedAt: gotNow,
				ExpiresAt:      gotExpires,
			}, nil
		},
	}, defaultTestConfig(func() time.Time { return now }))
	require.NoError(t, err)

	res, err := svc.Create(t.Context())
	require.NoError(t, err)
	require.True(t, res.Created)
	require.Equal(t, CookieActionSet, res.CookieAction)
	require.Len(t, res.RawToken, TokenLen)
	require.True(t, ValidateRawToken(res.RawToken))

	hash := HashToken(res.RawToken)
	require.Len(t, hash, 32)
	require.NotEqual(t, [32]byte{}, hash)

	for _, invalid := range []string{
		"",
		"short",
		strings.Repeat("a", 42),
		strings.Repeat("a", 44),
		strings.Repeat("a", 42) + "=",
		strings.Repeat("a", 42) + "+",
		strings.Repeat("a", 42) + "/",
		strings.Repeat("a", 42) + "\r",
		strings.Repeat("a", 42) + "\n",
		strings.Repeat("a", 42) + "!",
		// Non-canonical trailing bits for 32-byte RawURLEncoding (last char 'B' has non-zero unused low bits).
		strings.Repeat("A", 42) + "B",
	} {
		assert.False(t, ValidateRawToken(invalid), "token %q must be rejected", invalid)
	}
}

func TestResolveRejectsMalformedTokenWithoutRepositoryCall(t *testing.T) {
	svc, err := NewService(repoStub{
		getFn: func(context.Context, []byte, time.Time) (Session, error) {
			t.Fatal("repository must not be called for malformed token")
			return Session{}, nil
		},
	}, defaultTestConfig(nil))
	require.NoError(t, err)

	for _, raw := range []string{"", "bad-token", strings.Repeat("a", 42) + "=", strings.Repeat("a", 42) + "\n"} {
		_, err := svc.Resolve(t.Context(), raw)
		require.ErrorIs(t, err, ErrSessionNotFound)
	}
}

func TestResolveLifecycleBranches(t *testing.T) {
	baseTime := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	validToken := strings.Repeat("A", 43) // 43 * 'A' = 32 zero bytes -> canonical RawURLEncoding.
	require.True(t, ValidateRawToken(validToken))
	validHash := HashToken(validToken)
	sessionID := uuid.MustParse("11111111-1111-4111-8111-111111111111")

	t.Run("no-op within touch interval", func(t *testing.T) {
		now := baseTime.Add(30 * time.Minute)
		svc, err := NewService(repoStub{
			getFn: func(_ context.Context, hash []byte, gotNow time.Time) (Session, error) {
				assert.Equal(t, validHash[:], hash)
				assert.Equal(t, now, gotNow)
				return Session{
					ID:             sessionID,
					CreatedAt:      baseTime,
					LastSeenAt:     baseTime,
					TokenRotatedAt: baseTime,
					ExpiresAt:      baseTime.Add(90 * 24 * time.Hour),
				}, nil
			},
			touchFn: func(context.Context, uuid.UUID, time.Time, time.Time, bool) (Session, error) {
				t.Fatal("touch must not run inside TouchInterval")
				return Session{}, nil
			},
		}, defaultTestConfig(func() time.Time { return now }))
		require.NoError(t, err)

		res, err := svc.Resolve(t.Context(), validToken)
		require.NoError(t, err)
		assert.False(t, res.Created)
		assert.Equal(t, CookieActionNone, res.CookieAction)
		assert.Empty(t, res.RawToken)
	})

	t.Run("touch after touch interval preserves expires_at", func(t *testing.T) {
		now := baseTime.Add(2 * time.Hour)
		origExpires := baseTime.Add(90 * 24 * time.Hour)
		touchCalled := false

		svc, err := NewService(repoStub{
			getFn: func(context.Context, []byte, time.Time) (Session, error) {
				return Session{
					ID:             sessionID,
					CreatedAt:      baseTime,
					LastSeenAt:     baseTime,
					TokenRotatedAt: baseTime,
					ExpiresAt:      origExpires,
				}, nil
			},
			touchFn: func(_ context.Context, id uuid.UUID, gotNow, gotExpires time.Time, clearPrev bool) (Session, error) {
				touchCalled = true
				assert.Equal(t, sessionID, id)
				assert.Equal(t, now, gotNow)
				assert.Equal(t, origExpires, gotExpires)
				assert.False(t, clearPrev)
				return Session{ID: id, LastSeenAt: gotNow, ExpiresAt: gotExpires}, nil
			},
		}, defaultTestConfig(func() time.Time { return now }))
		require.NoError(t, err)

		res, err := svc.Resolve(t.Context(), validToken)
		require.NoError(t, err)
		assert.True(t, touchCalled)
		assert.Equal(t, CookieActionNone, res.CookieAction)
		assert.Equal(t, origExpires, res.Session.ExpiresAt)
	})

	t.Run("renew in [RenewAfter, RotateAfter) extends expires_at and sets cookie", func(t *testing.T) {
		now := baseTime.Add(16 * 24 * time.Hour)
		wantExpires := now.Add(90 * 24 * time.Hour)
		expiredPrev := now.Add(-time.Minute)

		svc, err := NewService(repoStub{
			getFn: func(context.Context, []byte, time.Time) (Session, error) {
				return Session{
					ID:                 sessionID,
					CreatedAt:          baseTime,
					LastSeenAt:         now.Add(-5 * time.Minute),
					TokenRotatedAt:     baseTime,
					ExpiresAt:          baseTime.Add(90 * 24 * time.Hour),
					PrevTokenExpiresAt: &expiredPrev,
				}, nil
			},
			touchFn: func(_ context.Context, id uuid.UUID, gotNow, gotExpires time.Time, clearPrev bool) (Session, error) {
				assert.Equal(t, sessionID, id)
				assert.Equal(t, now, gotNow)
				assert.Equal(t, wantExpires, gotExpires)
				assert.True(t, clearPrev)
				return Session{ID: id, LastSeenAt: gotNow, ExpiresAt: gotExpires}, nil
			},
		}, defaultTestConfig(func() time.Time { return now }))
		require.NoError(t, err)

		res, err := svc.Resolve(t.Context(), validToken)
		require.NoError(t, err)
		assert.Equal(t, CookieActionSet, res.CookieAction)
		assert.Equal(t, validToken, res.RawToken)
		assert.Equal(t, wantExpires, res.Session.ExpiresAt)
	})

	t.Run("rotate after RotateAfter generates new token and sets cookie", func(t *testing.T) {
		now := baseTime.Add(31 * 24 * time.Hour)

		svc, err := NewService(repoStub{
			getFn: func(context.Context, []byte, time.Time) (Session, error) {
				return Session{
					ID:             sessionID,
					CreatedAt:      baseTime,
					LastSeenAt:     now.Add(-10 * time.Minute),
					TokenRotatedAt: baseTime,
					ExpiresAt:      baseTime.Add(90 * 24 * time.Hour),
				}, nil
			},
			rotateFn: func(_ context.Context, id uuid.UUID, currentHash, newHash []byte, gotNow, prevValidUntil, sessionValidUntil time.Time) (Session, error) {
				assert.Equal(t, sessionID, id)
				assert.Equal(t, validHash[:], currentHash)
				assert.Len(t, newHash, 32)
				assert.NotEqual(t, currentHash, newHash)
				assert.Equal(t, now, gotNow)
				assert.Equal(t, now.Add(60*time.Second), prevValidUntil)
				assert.Equal(t, now.Add(90*24*time.Hour), sessionValidUntil)
				return Session{
					ID:                 id,
					LastSeenAt:         gotNow,
					TokenRotatedAt:     gotNow,
					ExpiresAt:          sessionValidUntil,
					PrevTokenExpiresAt: &prevValidUntil,
				}, nil
			},
		}, defaultTestConfig(func() time.Time { return now }))
		require.NoError(t, err)

		res, err := svc.Resolve(t.Context(), validToken)
		require.NoError(t, err)
		assert.Equal(t, CookieActionSet, res.CookieAction)
		assert.True(t, ValidateRawToken(res.RawToken))
		assert.NotEqual(t, validToken, res.RawToken)
	})

	t.Run("concurrent rotation race falls back to prev_token_hash lookup", func(t *testing.T) {
		now := baseTime.Add(31 * 24 * time.Hour)
		prevGrace := now.Add(59 * time.Second)
		calls := 0

		svc, err := NewService(repoStub{
			getFn: func(_ context.Context, hash []byte, gotNow time.Time) (Session, error) {
				calls++
				assert.Equal(t, validHash[:], hash)
				assert.Equal(t, now, gotNow)
				if calls == 1 {
					return Session{
						ID:             sessionID,
						CreatedAt:      baseTime,
						LastSeenAt:     now.Add(-time.Hour),
						TokenRotatedAt: baseTime,
						ExpiresAt:      baseTime.Add(90 * 24 * time.Hour),
					}, nil
				}
				return Session{
					ID:                 sessionID,
					CreatedAt:          baseTime,
					LastSeenAt:         now,
					TokenRotatedAt:     now,
					ExpiresAt:          now.Add(90 * 24 * time.Hour),
					PrevTokenExpiresAt: &prevGrace,
					MatchedPrev:        true,
				}, nil
			},
			rotateFn: func(context.Context, uuid.UUID, []byte, []byte, time.Time, time.Time, time.Time) (Session, error) {
				return Session{}, ErrSessionNotFound
			},
		}, defaultTestConfig(func() time.Time { return now }))
		require.NoError(t, err)

		res, err := svc.Resolve(t.Context(), validToken)
		require.NoError(t, err)
		assert.Equal(t, 2, calls)
		assert.Equal(t, sessionID, res.Session.ID)
		assert.True(t, res.Session.MatchedPrev)
		assert.Equal(t, CookieActionNone, res.CookieAction)
		assert.Empty(t, res.RawToken)
	})

	t.Run("matched_prev skips renew and rotation", func(t *testing.T) {
		now := baseTime.Add(31 * 24 * time.Hour)
		prevGrace := now.Add(30 * time.Second)

		svc, err := NewService(repoStub{
			getFn: func(context.Context, []byte, time.Time) (Session, error) {
				return Session{
					ID:                 sessionID,
					CreatedAt:          baseTime,
					LastSeenAt:         now.Add(-2 * time.Hour),
					TokenRotatedAt:     baseTime,
					ExpiresAt:          now.Add(10 * 24 * time.Hour),
					PrevTokenExpiresAt: &prevGrace,
					MatchedPrev:        true,
				}, nil
			},
			touchFn: func(context.Context, uuid.UUID, time.Time, time.Time, bool) (Session, error) {
				t.Fatal("matched_prev must not touch or renew")
				return Session{}, nil
			},
			rotateFn: func(context.Context, uuid.UUID, []byte, []byte, time.Time, time.Time, time.Time) (Session, error) {
				t.Fatal("matched_prev must not rotate")
				return Session{}, nil
			},
		}, defaultTestConfig(func() time.Time { return now }))
		require.NoError(t, err)

		res, err := svc.Resolve(t.Context(), validToken)
		require.NoError(t, err)
		assert.Equal(t, CookieActionNone, res.CookieAction)
		assert.True(t, res.Session.MatchedPrev)
	})

	t.Run("expired prev_token_hash triggers clearPrev even inside TouchInterval", func(t *testing.T) {
		now := baseTime.Add(30*24*time.Hour + 2*time.Minute)
		expiredPrev := now.Add(-time.Second)
		origExpires := now.Add(89 * 24 * time.Hour)
		touchCalled := false

		svc, err := NewService(repoStub{
			getFn: func(context.Context, []byte, time.Time) (Session, error) {
				return Session{
					ID:                 sessionID,
					CreatedAt:          baseTime,
					LastSeenAt:         now.Add(-2 * time.Minute),
					TokenRotatedAt:     now.Add(-2 * time.Minute),
					ExpiresAt:          origExpires,
					PrevTokenExpiresAt: &expiredPrev,
				}, nil
			},
			touchFn: func(_ context.Context, id uuid.UUID, gotNow, gotExpires time.Time, clearPrev bool) (Session, error) {
				touchCalled = true
				assert.Equal(t, sessionID, id)
				assert.Equal(t, now, gotNow)
				assert.Equal(t, origExpires, gotExpires)
				assert.True(t, clearPrev)
				return Session{ID: id, LastSeenAt: gotNow, ExpiresAt: gotExpires}, nil
			},
		}, defaultTestConfig(func() time.Time { return now }))
		require.NoError(t, err)

		res, err := svc.Resolve(t.Context(), validToken)
		require.NoError(t, err)
		assert.True(t, touchCalled)
		assert.Equal(t, CookieActionNone, res.CookieAction)
		assert.Nil(t, res.Session.PrevTokenExpiresAt)
	})

	t.Run("concurrent rotation race propagates error if retry also fails", func(t *testing.T) {
		now := baseTime.Add(31 * 24 * time.Hour)
		svc, err := NewService(repoStub{
			getFn: func(_ context.Context, _ []byte, _ time.Time) (Session, error) {
				return Session{
					ID:             sessionID,
					CreatedAt:      baseTime,
					LastSeenAt:     now,
					TokenRotatedAt: baseTime,
					ExpiresAt:      baseTime.Add(90 * 24 * time.Hour),
				}, nil
			},
			rotateFn: func(context.Context, uuid.UUID, []byte, []byte, time.Time, time.Time, time.Time) (Session, error) {
				return Session{}, ErrSessionNotFound
			},
		}, defaultTestConfig(func() time.Time { return now }))
		require.NoError(t, err)

		// Override getFn to return ErrSessionNotFound on second call.
		calls := 0
		svc.repo = repoStub{
			getFn: func(context.Context, []byte, time.Time) (Session, error) {
				calls++
				if calls == 1 {
					return Session{
						ID:             sessionID,
						CreatedAt:      baseTime,
						LastSeenAt:     now,
						TokenRotatedAt: baseTime,
						ExpiresAt:      baseTime.Add(90 * 24 * time.Hour),
					}, nil
				}
				return Session{}, ErrSessionNotFound
			},
			rotateFn: func(context.Context, uuid.UUID, []byte, []byte, time.Time, time.Time, time.Time) (Session, error) {
				return Session{}, ErrSessionNotFound
			},
		}
		_, err = svc.Resolve(t.Context(), validToken)
		require.ErrorIs(t, err, ErrSessionNotFound)

		// Propagate unexpected repository errors as well.
		boom := errors.New("db down")
		svc.repo = repoStub{
			getFn: func(context.Context, []byte, time.Time) (Session, error) {
				return Session{
					ID:             sessionID,
					CreatedAt:      baseTime,
					LastSeenAt:     now,
					TokenRotatedAt: baseTime,
					ExpiresAt:      baseTime.Add(90 * 24 * time.Hour),
				}, nil
			},
			rotateFn: func(context.Context, uuid.UUID, []byte, []byte, time.Time, time.Time, time.Time) (Session, error) {
				return Session{}, boom
			},
		}
		_, err = svc.Resolve(t.Context(), validToken)
		require.ErrorIs(t, err, boom)
	})
}

func TestNewServiceValidationAndHelpers(t *testing.T) {
	_, err := NewService(nil, defaultTestConfig(nil))
	require.Error(t, err)

	badConfigs := []Config{
		{SessionTTL: 0, TouchInterval: time.Hour, RenewAfter: 2 * time.Hour, RotateAfter: 3 * time.Hour, RotateGrace: time.Minute},
		{SessionTTL: 10 * time.Hour, TouchInterval: 0, RenewAfter: 2 * time.Hour, RotateAfter: 3 * time.Hour, RotateGrace: time.Minute},
		{SessionTTL: 10 * time.Hour, TouchInterval: 3 * time.Hour, RenewAfter: 2 * time.Hour, RotateAfter: 4 * time.Hour, RotateGrace: time.Minute},
		{SessionTTL: 10 * time.Hour, TouchInterval: time.Hour, RenewAfter: 3 * time.Hour, RotateAfter: 3 * time.Hour, RotateGrace: time.Minute},
		{SessionTTL: 10 * time.Hour, TouchInterval: time.Hour, RenewAfter: 2 * time.Hour, RotateAfter: 10 * time.Hour, RotateGrace: time.Minute},
		{SessionTTL: 10 * time.Hour, TouchInterval: time.Hour, RenewAfter: 2 * time.Hour, RotateAfter: 3 * time.Hour, RotateGrace: 0},
		{SessionTTL: 10 * time.Hour, TouchInterval: time.Hour, RenewAfter: 2 * time.Hour, RotateAfter: 3 * time.Hour, RotateGrace: 3 * time.Hour},
	}
	for _, cfg := range badConfigs {
		_, err = NewService(repoStub{}, cfg)
		require.Error(t, err)
	}

	input := CookieInput{State: CookieValid, RawToken: strings.Repeat("B", 43)}
	ctx := WithCookieInput(t.Context(), input)
	got, ok := CookieInputFromContext(ctx)
	require.True(t, ok)
	assert.Equal(t, input, got)

	_, ok = CookieInputFromContext(nil) //nolint:staticcheck // explicit nil context guard test
	assert.False(t, ok)

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	svc, err := NewService(repoStub{
		deleteFn: func(_ context.Context, cutoff time.Time, limit int32) (int64, error) {
			assert.Equal(t, now.Add(-30*24*time.Hour), cutoff)
			assert.Equal(t, int32(1000), limit)
			return 5, nil
		},
	}, defaultTestConfig(func() time.Time { return now }))
	require.NoError(t, err)

	deleted, err := svc.CleanupExpired(t.Context(), 30*24*time.Hour, 1000)
	require.NoError(t, err)
	assert.Equal(t, int64(5), deleted)
}

func TestLookupAndPrepareCreate(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	validToken := strings.Repeat("C", 42) + "A"
	sessionID := uuid.MustParse("12345678-1234-4123-8123-1234567890ab")

	svc, err := NewService(repoStub{
		getFn: func(_ context.Context, hash []byte, gotNow time.Time) (Session, error) {
			sum := HashToken(validToken)
			assert.Equal(t, sum[:], hash)
			assert.Equal(t, now, gotNow)
			return Session{ID: sessionID, ExpiresAt: now.Add(time.Hour)}, nil
		},
	}, defaultTestConfig(func() time.Time { return now }))
	require.NoError(t, err)

	_, err = svc.Lookup(t.Context(), "invalid")
	require.ErrorIs(t, err, ErrSessionNotFound)

	got, err := svc.Lookup(t.Context(), validToken)
	require.NoError(t, err)
	assert.Equal(t, sessionID, got.ID)

	prepared, err := svc.PrepareCreate()
	require.NoError(t, err)
	assert.True(t, ValidateRawToken(prepared.RawToken))
	assert.Equal(t, HashToken(prepared.RawToken), prepared.TokenHash)
	assert.Equal(t, now, prepared.Now)
	assert.Equal(t, now.Add(90*24*time.Hour), prepared.ExpiresAt)
}
