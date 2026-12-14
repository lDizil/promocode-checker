package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/backend/internal/guest"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

var _ guest.Repository = (*CatalogStore)(nil)

func (s *CatalogStore) CreateGuestSession(ctx context.Context, tokenHash []byte, now, expiresAt time.Time) (guest.Session, error) {
	row, err := s.queries.CreateGuestSession(ctx, catalogsql.CreateGuestSessionParams{
		TokenHash: tokenHash,
		Now:       now.UTC(),
		ExpiresAt: expiresAt.UTC(),
	})
	if err != nil {
		return guest.Session{}, fmt.Errorf("create guest session: %w", err)
	}
	return mapGuestSession(
		row.ID,
		row.CreatedAt,
		row.LastSeenAt,
		row.TokenRotatedAt,
		row.ExpiresAt,
		row.PrevTokenExpiresAt,
		false,
	), nil
}

func (s *CatalogStore) GetGuestSessionByTokenHash(ctx context.Context, tokenHash []byte, now time.Time) (guest.Session, error) {
	row, err := s.queries.GetGuestSessionByTokenHash(ctx, catalogsql.GetGuestSessionByTokenHashParams{
		TokenHash: tokenHash,
		Now:       now.UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return guest.Session{}, guest.ErrSessionNotFound
	}
	if err != nil {
		return guest.Session{}, fmt.Errorf("get guest session by token hash: %w", err)
	}
	return mapGuestSession(
		row.ID,
		row.CreatedAt,
		row.LastSeenAt,
		row.TokenRotatedAt,
		row.ExpiresAt,
		row.PrevTokenExpiresAt,
		row.MatchedPrev,
	), nil
}

func (s *CatalogStore) TouchGuestSession(ctx context.Context, id uuid.UUID, now, expiresAt time.Time, clearPrev bool) (guest.Session, error) {
	row, err := s.queries.TouchGuestSession(ctx, catalogsql.TouchGuestSessionParams{
		Now:       now.UTC(),
		ExpiresAt: expiresAt.UTC(),
		ClearPrev: clearPrev,
		ID:        id,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return guest.Session{}, guest.ErrSessionNotFound
	}
	if err != nil {
		return guest.Session{}, fmt.Errorf("touch guest session: %w", err)
	}
	return mapGuestSession(
		row.ID,
		row.CreatedAt,
		row.LastSeenAt,
		row.TokenRotatedAt,
		row.ExpiresAt,
		row.PrevTokenExpiresAt,
		false,
	), nil
}

func (s *CatalogStore) RotateGuestSessionToken(
	ctx context.Context,
	id uuid.UUID,
	currentHash, newHash []byte,
	now, prevExpiresAt, expiresAt time.Time,
) (guest.Session, error) {
	prevUTC := prevExpiresAt.UTC()
	row, err := s.queries.RotateGuestSessionToken(ctx, catalogsql.RotateGuestSessionTokenParams{
		PrevExpiresAt:    &prevUTC,
		NewTokenHash:     newHash,
		Now:              now.UTC(),
		ExpiresAt:        expiresAt.UTC(),
		ID:               id,
		CurrentTokenHash: currentHash,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return guest.Session{}, guest.ErrSessionNotFound
	}
	if err != nil {
		return guest.Session{}, fmt.Errorf("rotate guest session token: %w", err)
	}
	return mapGuestSession(
		row.ID,
		row.CreatedAt,
		row.LastSeenAt,
		row.TokenRotatedAt,
		row.ExpiresAt,
		row.PrevTokenExpiresAt,
		false,
	), nil
}

func (s *CatalogStore) DeleteExpiredGuestSessions(ctx context.Context, cutoff time.Time, batchLimit int32) (int64, error) {
	deleted, err := s.queries.DeleteExpiredGuestSessions(ctx, catalogsql.DeleteExpiredGuestSessionsParams{
		Cutoff:     cutoff.UTC(),
		BatchLimit: batchLimit,
	})
	if err != nil {
		return 0, fmt.Errorf("delete expired guest sessions: %w", err)
	}
	return deleted, nil
}

func mapGuestSession(
	id uuid.UUID,
	createdAt, lastSeenAt, tokenRotatedAt, expiresAt time.Time,
	prevTokenExpiresAt *time.Time,
	matchedPrev bool,
) guest.Session {
	return guest.Session{
		ID:                 id,
		CreatedAt:          createdAt.UTC(),
		LastSeenAt:         lastSeenAt.UTC(),
		TokenRotatedAt:     tokenRotatedAt.UTC(),
		ExpiresAt:          expiresAt.UTC(),
		PrevTokenExpiresAt: utcTime(prevTokenExpiresAt),
		MatchedPrev:        matchedPrev,
	}
}
