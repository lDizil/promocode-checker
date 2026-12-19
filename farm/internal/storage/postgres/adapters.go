package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/farm/internal/domain"
)

func (s *Store) ListAdapters(ctx context.Context) ([]domain.Adapter, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT merchant_slug, display_name, platforms, enabled, max_rps, cooldown_sec,
		       circuit_failure_threshold, circuit_state, circuit_failures,
		       circuit_open_until, last_dispatch_at, config_json, updated_at
		FROM adapters
		ORDER BY merchant_slug ASC
	`)
	if err != nil {
		return nil, wrapQueryErr("list adapters", err)
	}
	defer rows.Close()

	adapters := make([]domain.Adapter, 0)
	for rows.Next() {
		a, err := scanAdapter(rows)
		if err != nil {
			return nil, err
		}
		adapters = append(adapters, a)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("iterate adapters", err)
	}
	return adapters, nil
}

func (s *Store) UpsertAdapter(ctx context.Context, input domain.UpsertAdapterInput) (domain.Adapter, error) {
	now := s.now()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Adapter{}, wrapQueryErr("begin upsert adapter tx", err)
	}
	defer rollbackQuietly(ctx, tx)

	current, exists, err := lockAdapter(ctx, tx, input.MerchantSlug)
	if err != nil {
		return domain.Adapter{}, err
	}

	var saved domain.Adapter
	if !exists {
		saved, err = insertAdapter(ctx, tx, input, now)
	} else {
		saved, err = updateAdapter(ctx, tx, current, input, now)
	}
	if err != nil {
		return domain.Adapter{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Adapter{}, wrapQueryErr("commit adapter tx", err)
	}
	saved.Platforms = normalizeStringSlice(saved.Platforms)
	return saved, nil
}

func lockAdapter(ctx context.Context, tx pgx.Tx, merchantSlug string) (domain.Adapter, bool, error) {
	a, err := scanAdapter(tx.QueryRow(ctx, `
		SELECT merchant_slug, display_name, platforms, enabled, max_rps, cooldown_sec,
		       circuit_failure_threshold, circuit_state, circuit_failures,
		       circuit_open_until, last_dispatch_at, config_json, updated_at
		FROM adapters
		WHERE merchant_slug = $1
		FOR UPDATE
	`, merchantSlug))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Adapter{}, false, nil
	}
	if err != nil {
		return domain.Adapter{}, false, wrapQueryErr("lock adapter", err)
	}
	return a, true, nil
}

func insertAdapter(ctx context.Context, tx pgx.Tx, input domain.UpsertAdapterInput, now time.Time) (domain.Adapter, error) {
	if input.DisplayName == nil || len(input.Platforms) == 0 {
		return domain.Adapter{}, domain.InvalidInput("display_name and platforms are required when creating a new adapter")
	}
	enabled := derefOr(input.Enabled, true)
	maxRPS := derefOr(input.MaxRPS, 0.2)
	cooldownSec := derefOr(input.CooldownSec, 300)
	threshold := derefOr(input.CircuitFailureThreshold, 3)

	saved, err := scanAdapter(tx.QueryRow(ctx, `
		INSERT INTO adapters (
			merchant_slug, display_name, platforms, enabled, max_rps,
			cooldown_sec, circuit_failure_threshold, config_json, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING merchant_slug, display_name, platforms, enabled, max_rps, cooldown_sec,
		          circuit_failure_threshold, circuit_state, circuit_failures,
		          circuit_open_until, last_dispatch_at, config_json, updated_at
	`, input.MerchantSlug, *input.DisplayName, input.Platforms, enabled, maxRPS,
		cooldownSec, threshold, normalizeJSONObject(input.ConfigJSON), now))
	if err != nil {
		return domain.Adapter{}, wrapQueryErr("insert adapter", err)
	}
	return saved, nil
}

func updateAdapter(
	ctx context.Context,
	tx pgx.Tx,
	current domain.Adapter,
	input domain.UpsertAdapterInput,
	now time.Time,
) (domain.Adapter, error) {
	displayName := derefOr(input.DisplayName, current.DisplayName)
	platforms := current.Platforms
	if len(input.Platforms) > 0 {
		platforms = input.Platforms
	}
	enabled := derefOr(input.Enabled, current.Enabled)
	maxRPS := derefOr(input.MaxRPS, current.MaxRPS)
	cooldownSec := derefOr(input.CooldownSec, current.CooldownSec)
	threshold := derefOr(input.CircuitFailureThreshold, current.CircuitFailureThreshold)
	cfgJSON := current.ConfigJSON
	if len(input.ConfigJSON) > 0 {
		cfgJSON = input.ConfigJSON
	}

	saved, err := scanAdapter(tx.QueryRow(ctx, `
		UPDATE adapters
		SET display_name = $2,
		    platforms = $3,
		    enabled = $4,
		    max_rps = $5,
		    cooldown_sec = $6,
		    circuit_failure_threshold = $7,
		    config_json = $8,
		    updated_at = $9
		WHERE merchant_slug = $1
		RETURNING merchant_slug, display_name, platforms, enabled, max_rps, cooldown_sec,
		          circuit_failure_threshold, circuit_state, circuit_failures,
		          circuit_open_until, last_dispatch_at, config_json, updated_at
	`, input.MerchantSlug, displayName, platforms, enabled, maxRPS,
		cooldownSec, threshold, normalizeJSONObject(cfgJSON), now))
	if err != nil {
		return domain.Adapter{}, wrapQueryErr("update adapter", err)
	}
	return saved, nil
}

func derefOr[T any](ptr *T, fallback T) T {
	if ptr != nil {
		return *ptr
	}
	return fallback
}

func (s *Store) ResetAdapterCircuit(ctx context.Context, merchantSlug string) (domain.Adapter, error) {
	var a domain.Adapter
	err := s.pool.QueryRow(ctx, `
		UPDATE adapters
		SET circuit_state = 'closed',
		    circuit_failures = 0,
		    circuit_open_until = NULL,
		    updated_at = $2
		WHERE merchant_slug = $1
		RETURNING merchant_slug, display_name, platforms, enabled, max_rps, cooldown_sec,
		          circuit_failure_threshold, circuit_state, circuit_failures,
		          circuit_open_until, last_dispatch_at, config_json, updated_at
	`, merchantSlug, s.now()).Scan(
		&a.MerchantSlug, &a.DisplayName, &a.Platforms, &a.Enabled,
		&a.MaxRPS, &a.CooldownSec, &a.CircuitFailureThreshold,
		&a.CircuitState, &a.CircuitFailures, &a.CircuitOpenUntil,
		&a.LastDispatchAt, &a.ConfigJSON, &a.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Adapter{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Adapter{}, wrapQueryErr("reset adapter circuit", err)
	}
	a.Platforms = normalizeStringSlice(a.Platforms)
	return a, nil
}

func (s *Store) GetCapabilities(ctx context.Context) (domain.Capabilities, error) {
	now := s.now()
	adapters, err := s.ListAdapters(ctx)
	if err != nil {
		return domain.Capabilities{}, err
	}

	sessionStats, err := s.loadHealthySessionStats(ctx)
	if err != nil {
		return domain.Capabilities{}, err
	}
	slotCounts, err := s.loadOnlineSlotCounts(ctx)
	if err != nil {
		return domain.Capabilities{}, err
	}

	merchants := make([]domain.MerchantCapability, 0, len(adapters))
	for i := range adapters {
		a := &adapters[i]
		stats := sessionStats[a.MerchantSlug]
		onlineSlots := countMatchingSlots(a.Platforms, slotCounts)
		effCircuit, circuitBlocked := effectiveCircuitState(a.CircuitState, a.CircuitOpenUntil, now)
		merchants = append(merchants, domain.MerchantCapability{
			MerchantSlug:    a.MerchantSlug,
			DisplayName:     a.DisplayName,
			Platforms:       normalizeStringSlice(a.Platforms),
			CustomerTypes:   stats.customerTypes(),
			Regions:         stats.regions(),
			Available:       a.Enabled && !circuitBlocked && stats.count > 0 && onlineSlots > 0,
			CircuitState:    effCircuit,
			HealthySessions: stats.count,
			OnlineSlots:     onlineSlots,
		})
	}

	return domain.Capabilities{
		GeneratedAt: now,
		Merchants:   merchants,
	}, nil
}

type healthySessionAgg struct {
	count       int
	customerSet map[string]struct{}
	regionSet   map[string]struct{}
}

func (a healthySessionAgg) customerTypes() []string {
	if len(a.customerSet) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(a.customerSet))
	for k := range a.customerSet {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (a healthySessionAgg) regions() []string {
	if len(a.regionSet) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(a.regionSet))
	for k := range a.regionSet {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (s *Store) loadHealthySessionStats(ctx context.Context) (map[string]healthySessionAgg, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT s.merchant_slug, s.customer_type, s.region
		FROM sessions s
		JOIN adapters a ON a.merchant_slug = s.merchant_slug
		WHERE s.status IN ('ready', 'busy')
		  AND s.platform = ANY(a.platforms)
	`)
	if err != nil {
		return nil, wrapQueryErr("load healthy session stats", err)
	}
	defer rows.Close()

	res := make(map[string]healthySessionAgg)
	for rows.Next() {
		var slug, customerType, region string
		if err := rows.Scan(&slug, &customerType, &region); err != nil {
			return nil, wrapQueryErr("scan session capability", err)
		}
		agg, ok := res[slug]
		if !ok {
			agg = healthySessionAgg{
				customerSet: make(map[string]struct{}),
				regionSet:   make(map[string]struct{}),
			}
		}
		agg.count++
		if customerType == domain.CustomerTypeAll {
			agg.customerSet[domain.CustomerTypeNew] = struct{}{}
			agg.customerSet[domain.CustomerTypeExisting] = struct{}{}
		} else {
			agg.customerSet[customerType] = struct{}{}
		}
		agg.regionSet[region] = struct{}{}
		res[slug] = agg
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("iterate session capability", err)
	}
	return res, nil
}

func (s *Store) loadOnlineSlotCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.platform, COUNT(*)::int
		FROM devices d
		JOIN nodes n ON n.id = d.node_id
		WHERE n.status = 'online'
		  AND d.rotation_status = 'active'
		  AND d.slot_status <> 'offline'
		GROUP BY d.platform
	`)
	if err != nil {
		return nil, wrapQueryErr("load online slot counts", err)
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var platform string
		var count int
		if err := rows.Scan(&platform, &count); err != nil {
			return nil, wrapQueryErr("scan slot count", err)
		}
		counts[platform] = count
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("iterate slot counts", err)
	}
	return counts, nil
}

func countMatchingSlots(platforms []string, byPlatform map[string]int) int {
	total := 0
	for _, p := range platforms {
		total += byPlatform[p]
	}
	return total
}

func effectiveCircuitState(state string, openUntil *time.Time, now time.Time) (string, bool) {
	if state != domain.CircuitOpen {
		return state, false
	}
	if openUntil != nil && !openUntil.After(now) {
		return domain.CircuitHalfOpen, false
	}
	return domain.CircuitOpen, true
}

func scanAdapter(row pgx.Row) (domain.Adapter, error) {
	var a domain.Adapter
	if err := row.Scan(
		&a.MerchantSlug, &a.DisplayName, &a.Platforms, &a.Enabled,
		&a.MaxRPS, &a.CooldownSec, &a.CircuitFailureThreshold,
		&a.CircuitState, &a.CircuitFailures, &a.CircuitOpenUntil,
		&a.LastDispatchAt, &a.ConfigJSON, &a.UpdatedAt,
	); err != nil {
		return domain.Adapter{}, wrapQueryErr("scan adapter", err)
	}
	a.Platforms = normalizeStringSlice(a.Platforms)
	return a, nil
}
