package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/farm/internal/domain"
)

func (s *Store) ListSessions(ctx context.Context, filter domain.SessionFilter) ([]domain.Session, error) {
	var where []string
	var args []any

	if filter.MerchantSlug != "" {
		args = append(args, filter.MerchantSlug)
		where = append(where, fmt.Sprintf("merchant_slug = $%d", len(args)))
	}
	if filter.Platform != "" {
		args = append(args, filter.Platform)
		where = append(where, fmt.Sprintf("platform = $%d", len(args)))
	}
	if filter.Status != "" {
		args = append(args, filter.Status)
		where = append(where, fmt.Sprintf("status = $%d", len(args)))
	}

	query := `
		SELECT id, merchant_slug, platform, customer_type, region, account_label,
		       (octet_length(auth_state_encrypted) > 0) AS has_auth_state,
		       proxy_id, status, cooldown_until, last_used_at, fail_streak, notes, created_at, updated_at
		FROM sessions`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY merchant_slug ASC, account_label ASC"

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, wrapQueryErr("list sessions", err)
	}
	defer rows.Close()

	sessions := make([]domain.Session, 0)
	for rows.Next() {
		var sess domain.Session
		if err := rows.Scan(
			&sess.ID, &sess.MerchantSlug, &sess.Platform, &sess.CustomerType, &sess.Region, &sess.AccountLabel,
			&sess.HasAuthState, &sess.ProxyID, &sess.Status, &sess.CooldownUntil, &sess.LastUsedAt,
			&sess.FailStreak, &sess.Notes, &sess.CreatedAt, &sess.UpdatedAt,
		); err != nil {
			return nil, wrapQueryErr("scan session", err)
		}
		sessions = append(sessions, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("iterate sessions", err)
	}
	return sessions, nil
}

func (s *Store) CreateSession(ctx context.Context, input domain.CreateSessionInput) (domain.Session, error) {
	now := s.now()
	var sess domain.Session
	err := s.pool.QueryRow(ctx, `
		INSERT INTO sessions (
			merchant_slug, platform, customer_type, region, account_label,
			auth_state_encrypted, proxy_id, status, notes, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)
		RETURNING id, merchant_slug, platform, customer_type, region, account_label,
		          (octet_length(auth_state_encrypted) > 0) AS has_auth_state,
		          proxy_id, status, cooldown_until, last_used_at, fail_streak, notes, created_at, updated_at
	`, input.MerchantSlug, input.Platform, input.CustomerType, input.Region, input.AccountLabel,
		input.AuthStateEncrypted, input.ProxyID, input.Status, input.Notes, now).Scan(
		&sess.ID, &sess.MerchantSlug, &sess.Platform, &sess.CustomerType, &sess.Region, &sess.AccountLabel,
		&sess.HasAuthState, &sess.ProxyID, &sess.Status, &sess.CooldownUntil, &sess.LastUsedAt,
		&sess.FailStreak, &sess.Notes, &sess.CreatedAt, &sess.UpdatedAt,
	)
	if isPGCode(err, pgErrUniqueViolation) {
		return domain.Session{}, domain.ErrConflict
	}
	if isPGCode(err, pgErrForeignKeyViolation) {
		return domain.Session{}, domain.InvalidInput("unknown merchant_slug or proxy_id")
	}
	if err != nil {
		return domain.Session{}, wrapQueryErr("create session", err)
	}
	return sess, nil
}

func (s *Store) UpdateSession(ctx context.Context, id uuid.UUID, input domain.UpdateSessionInput) (domain.Session, error) {
	var sets []string
	var args []any
	addArg := func(v any) int {
		args = append(args, v)
		return len(args)
	}

	if input.Status != nil {
		sets = append(sets, fmt.Sprintf("status = $%d", addArg(*input.Status)))
		if *input.Status == domain.SessionStatusReady {
			sets = append(sets, "cooldown_until = NULL", "fail_streak = 0")
		}
	}
	if input.ResetCooldown {
		sets = append(sets, "cooldown_until = NULL", "fail_streak = 0")
		if input.Status == nil {
			sets = append(sets, "status = CASE WHEN status = 'cooldown' THEN 'ready' ELSE status END")
		}
	} else if input.CooldownUntilSet {
		sets = append(sets, fmt.Sprintf("cooldown_until = $%d", addArg(input.CooldownUntil)))
	}
	if input.ProxyIDSet {
		sets = append(sets, fmt.Sprintf("proxy_id = $%d", addArg(input.ProxyID)))
	}
	if input.Notes != nil {
		sets = append(sets, fmt.Sprintf("notes = $%d", addArg(*input.Notes)))
	}
	if len(input.AuthStateEncrypted) > 0 {
		sets = append(sets, fmt.Sprintf("auth_state_encrypted = $%d", addArg(input.AuthStateEncrypted)))
	}

	sets = append(sets, fmt.Sprintf("updated_at = $%d", addArg(s.now())))
	idArg := addArg(id)

	query := fmt.Sprintf(`
		UPDATE sessions
		SET %s
		WHERE id = $%d
		RETURNING id, merchant_slug, platform, customer_type, region, account_label,
		          (octet_length(auth_state_encrypted) > 0) AS has_auth_state,
		          proxy_id, status, cooldown_until, last_used_at, fail_streak, notes, created_at, updated_at
	`, strings.Join(sets, ", "), idArg)

	var sess domain.Session
	err := s.pool.QueryRow(ctx, query, args...).Scan(
		&sess.ID, &sess.MerchantSlug, &sess.Platform, &sess.CustomerType, &sess.Region, &sess.AccountLabel,
		&sess.HasAuthState, &sess.ProxyID, &sess.Status, &sess.CooldownUntil, &sess.LastUsedAt,
		&sess.FailStreak, &sess.Notes, &sess.CreatedAt, &sess.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Session{}, domain.ErrNotFound
	}
	if isPGCode(err, pgErrForeignKeyViolation) {
		return domain.Session{}, domain.InvalidInput("unknown proxy_id")
	}
	if err != nil {
		return domain.Session{}, wrapQueryErr("update session", err)
	}
	return sess, nil
}

func (s *Store) DeleteSession(ctx context.Context, id uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrapQueryErr("begin delete session tx", err)
	}
	defer rollbackQuietly(ctx, tx)

	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM sessions WHERE id = $1 FOR UPDATE`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return wrapQueryErr("lock session for delete", err)
	}
	if status == domain.SessionStatusBusy {
		return domain.ErrInvalidState
	}

	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id); err != nil {
		return wrapQueryErr("delete session", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return wrapQueryErr("commit delete session tx", err)
	}
	return nil
}
