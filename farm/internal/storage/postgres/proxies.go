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

func (s *Store) ListProxies(ctx context.Context) ([]domain.Proxy, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, label, scheme, endpoint, (auth_encrypted IS NOT NULL) AS has_auth,
		       region, health_status, fail_count, cooldown_until, last_checked_at, created_at, updated_at
		FROM proxies
		ORDER BY label ASC
	`)
	if err != nil {
		return nil, wrapQueryErr("list proxies", err)
	}
	defer rows.Close()

	proxies := make([]domain.Proxy, 0)
	for rows.Next() {
		var p domain.Proxy
		if err := rows.Scan(
			&p.ID, &p.Label, &p.Scheme, &p.Endpoint, &p.HasAuth,
			&p.Region, &p.HealthStatus, &p.FailCount, &p.CooldownUntil, &p.LastCheckedAt,
			&p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, wrapQueryErr("scan proxy", err)
		}
		proxies = append(proxies, p)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("iterate proxies", err)
	}
	return proxies, nil
}

func (s *Store) CreateProxy(ctx context.Context, input domain.CreateProxyInput) (domain.Proxy, error) {
	now := s.now()
	var p domain.Proxy
	err := s.pool.QueryRow(ctx, `
		INSERT INTO proxies (label, scheme, endpoint, auth_encrypted, region, health_status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
		RETURNING id, label, scheme, endpoint, (auth_encrypted IS NOT NULL) AS has_auth,
		          region, health_status, fail_count, cooldown_until, last_checked_at, created_at, updated_at
	`, input.Label, input.Scheme, input.Endpoint, input.AuthEncrypted, input.Region, input.HealthStatus, now).Scan(
		&p.ID, &p.Label, &p.Scheme, &p.Endpoint, &p.HasAuth,
		&p.Region, &p.HealthStatus, &p.FailCount, &p.CooldownUntil, &p.LastCheckedAt,
		&p.CreatedAt, &p.UpdatedAt,
	)
	if isPGCode(err, pgErrUniqueViolation) {
		return domain.Proxy{}, domain.ErrConflict
	}
	if err != nil {
		return domain.Proxy{}, wrapQueryErr("create proxy", err)
	}
	return p, nil
}

func (s *Store) UpdateProxy(ctx context.Context, id uuid.UUID, input domain.UpdateProxyInput) (domain.Proxy, error) {
	var sets []string
	var args []any
	addArg := func(v any) int {
		args = append(args, v)
		return len(args)
	}

	if input.Scheme != nil {
		sets = append(sets, fmt.Sprintf("scheme = $%d", addArg(*input.Scheme)))
	}
	if input.Endpoint != nil {
		sets = append(sets, fmt.Sprintf("endpoint = $%d", addArg(*input.Endpoint)))
	}
	if input.ClearAuth {
		sets = append(sets, "auth_encrypted = NULL")
	} else if len(input.AuthEncrypted) > 0 {
		sets = append(sets, fmt.Sprintf("auth_encrypted = $%d", addArg(input.AuthEncrypted)))
	}
	if input.Region != nil {
		sets = append(sets, fmt.Sprintf("region = $%d", addArg(*input.Region)))
	}
	if input.HealthStatus != nil {
		sets = append(sets, fmt.Sprintf("health_status = $%d", addArg(*input.HealthStatus)))
		if *input.HealthStatus == domain.ProxyHealthHealthy {
			sets = append(sets, "fail_count = 0", "cooldown_until = NULL")
		}
	}
	if input.ResetCooldown {
		sets = append(sets, "cooldown_until = NULL", "fail_count = 0")
	} else if input.CooldownUntilSet {
		sets = append(sets, fmt.Sprintf("cooldown_until = $%d", addArg(input.CooldownUntil)))
	}

	sets = append(sets, fmt.Sprintf("updated_at = $%d", addArg(s.now())))
	idArg := addArg(id)

	query := fmt.Sprintf(`
		UPDATE proxies
		SET %s
		WHERE id = $%d
		RETURNING id, label, scheme, endpoint, (auth_encrypted IS NOT NULL) AS has_auth,
		          region, health_status, fail_count, cooldown_until, last_checked_at, created_at, updated_at
	`, strings.Join(sets, ", "), idArg)

	var p domain.Proxy
	err := s.pool.QueryRow(ctx, query, args...).Scan(
		&p.ID, &p.Label, &p.Scheme, &p.Endpoint, &p.HasAuth,
		&p.Region, &p.HealthStatus, &p.FailCount, &p.CooldownUntil, &p.LastCheckedAt,
		&p.CreatedAt, &p.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Proxy{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Proxy{}, wrapQueryErr("update proxy", err)
	}
	return p, nil
}

func (s *Store) DeleteProxy(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM proxies WHERE id = $1`, id)
	if err != nil {
		return wrapQueryErr("delete proxy", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
