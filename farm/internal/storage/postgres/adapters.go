package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/farm/internal/domain"
)

const adapterSelectCols = `
	merchant_slug, display_name, platforms, enabled, max_rps, cooldown_sec,
	circuit_failure_threshold, circuit_state, circuit_failures,
	circuit_open_until, last_dispatch_at, config_json, updated_at
`

func (s *Store) ListAdapters(ctx context.Context) ([]domain.Adapter, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+adapterSelectCols+` FROM adapters ORDER BY merchant_slug ASC`)
	if err != nil {
		return nil, wrapQueryErr("list adapters", err)
	}
	defer rows.Close()

	adapters := make([]domain.Adapter, 0)
	for rows.Next() {
		a, scanErr := scanAdapter(rows)
		if scanErr != nil {
			return nil, scanErr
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
	var cfgArg any
	if len(input.ConfigJSON) > 0 {
		cfgArg = input.ConfigJSON
	}

	if input.DisplayName != nil && len(input.Platforms) > 0 {
		saved, err := scanAdapter(s.pool.QueryRow(ctx, `
			INSERT INTO adapters (
				merchant_slug, display_name, platforms, enabled, max_rps,
				cooldown_sec, circuit_failure_threshold, config_json, updated_at
			)
			VALUES (
				$1,
				$2,
				$3,
				COALESCE($4::boolean, true),
				COALESCE($5::double precision, 0.2),
				COALESCE($6::integer, 300),
				COALESCE($7::integer, 3),
				COALESCE($8::jsonb, '{}'::jsonb),
				$9
			)
			ON CONFLICT (merchant_slug) DO UPDATE SET
				display_name = EXCLUDED.display_name,
				platforms = EXCLUDED.platforms,
				enabled = COALESCE($4::boolean, adapters.enabled),
				max_rps = COALESCE($5::double precision, adapters.max_rps),
				cooldown_sec = COALESCE($6::integer, adapters.cooldown_sec),
				circuit_failure_threshold = COALESCE($7::integer, adapters.circuit_failure_threshold),
				config_json = COALESCE($8::jsonb, adapters.config_json),
				updated_at = EXCLUDED.updated_at
			RETURNING `+adapterSelectCols,
			input.MerchantSlug, *input.DisplayName, input.Platforms, input.Enabled,
			input.MaxRPS, input.CooldownSec, input.CircuitFailureThreshold, cfgArg, now,
		))
		if err != nil {
			return domain.Adapter{}, wrapQueryErr("upsert adapter", err)
		}
		return saved, nil
	}

	var platformsArg any
	if len(input.Platforms) > 0 {
		platformsArg = input.Platforms
	}
	saved, err := scanAdapter(s.pool.QueryRow(ctx, `
		UPDATE adapters
		SET display_name = COALESCE($2::text, display_name),
		    platforms = COALESCE($3::text[], platforms),
		    enabled = COALESCE($4::boolean, enabled),
		    max_rps = COALESCE($5::double precision, max_rps),
		    cooldown_sec = COALESCE($6::integer, cooldown_sec),
		    circuit_failure_threshold = COALESCE($7::integer, circuit_failure_threshold),
		    config_json = COALESCE($8::jsonb, config_json),
		    updated_at = $9
		WHERE merchant_slug = $1
		RETURNING `+adapterSelectCols,
		input.MerchantSlug, input.DisplayName, platformsArg, input.Enabled,
		input.MaxRPS, input.CooldownSec, input.CircuitFailureThreshold, cfgArg, now,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Adapter{}, domain.InvalidInput("display_name and platforms are required when creating a new adapter")
	}
	if err != nil {
		return domain.Adapter{}, wrapQueryErr("update adapter", err)
	}
	return saved, nil
}

func (s *Store) ResetAdapterCircuit(ctx context.Context, merchantSlug string) (domain.Adapter, error) {
	a, err := scanAdapter(s.pool.QueryRow(ctx, `
		UPDATE adapters
		SET circuit_state = 'closed',
		    circuit_failures = 0,
		    circuit_open_until = NULL,
		    updated_at = $2
		WHERE merchant_slug = $1
		RETURNING `+adapterSelectCols, merchantSlug, s.now()))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Adapter{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Adapter{}, wrapQueryErr("reset adapter circuit", err)
	}
	return a, nil
}

func (s *Store) GetCapabilities(ctx context.Context) (domain.Capabilities, error) {
	now := s.now()
	adapters, err := s.ListAdapters(ctx)
	if err != nil {
		return domain.Capabilities{}, err
	}

	sessionStats, err := s.loadHealthySessionStatsByPlatform(ctx)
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
		byPlatform := sessionStats[a.MerchantSlug]
		livePlatforms, healthyCount, onlineSlots, customerTypes, regions := intersectLivePlatforms(a.Platforms, byPlatform, slotCounts)
		effCircuit, circuitBlocked := domain.EffectiveCircuitState(a.CircuitState, a.CircuitOpenUntil, now)
		merchants = append(merchants, domain.MerchantCapability{
			MerchantSlug:    a.MerchantSlug,
			DisplayName:     a.DisplayName,
			Platforms:       livePlatforms,
			CustomerTypes:   customerTypes,
			Regions:         regions,
			Available:       a.Enabled && !circuitBlocked && len(livePlatforms) > 0,
			CircuitState:    effCircuit,
			HealthySessions: healthyCount,
			OnlineSlots:     onlineSlots,
		})
	}

	return domain.Capabilities{
		GeneratedAt: now,
		Merchants:   merchants,
	}, nil
}

type platformSessionAgg struct {
	count       int
	customerSet map[string]struct{}
	regionSet   map[string]struct{}
}

func intersectLivePlatforms(
	adapterPlatforms []string,
	sessionsByPlatform map[string]platformSessionAgg,
	slotsByPlatform map[string]int,
) (livePlatforms []string, healthyCount, onlineSlots int, customerTypes, regions []string) {
	livePlatforms = make([]string, 0, len(adapterPlatforms))
	custSet := make(map[string]struct{})
	regSet := make(map[string]struct{})

	for _, p := range adapterPlatforms {
		sessAgg, hasSess := sessionsByPlatform[p]
		slots := slotsByPlatform[p]
		if !hasSess || sessAgg.count == 0 || slots == 0 {
			continue
		}
		livePlatforms = append(livePlatforms, p)
		healthyCount += sessAgg.count
		onlineSlots += slots
		for ct := range sessAgg.customerSet {
			custSet[ct] = struct{}{}
		}
		for reg := range sessAgg.regionSet {
			regSet[reg] = struct{}{}
		}
	}

	return livePlatforms, healthyCount, onlineSlots, sortedKeys(custSet), sortedKeys(regSet)
}

func sortedKeys(set map[string]struct{}) []string {
	if len(set) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (s *Store) loadHealthySessionStatsByPlatform(ctx context.Context) (map[string]map[string]platformSessionAgg, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT s.merchant_slug, s.platform, s.customer_type, s.region
		FROM sessions s
		JOIN adapters a ON a.merchant_slug = s.merchant_slug
		WHERE s.status IN ('ready', 'busy')
		  AND s.platform = ANY(a.platforms)
	`)
	if err != nil {
		return nil, wrapQueryErr("load healthy session stats", err)
	}
	defer rows.Close()

	res := make(map[string]map[string]platformSessionAgg)
	for rows.Next() {
		var slug, platform, customerType, region string
		if scanErr := rows.Scan(&slug, &platform, &customerType, &region); scanErr != nil {
			return nil, wrapQueryErr("scan session capability", scanErr)
		}
		byPlatform, ok := res[slug]
		if !ok {
			byPlatform = make(map[string]platformSessionAgg)
			res[slug] = byPlatform
		}
		agg, exists := byPlatform[platform]
		if !exists {
			agg = platformSessionAgg{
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
		byPlatform[platform] = agg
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
		if scanErr := rows.Scan(&platform, &count); scanErr != nil {
			return nil, wrapQueryErr("scan slot count", scanErr)
		}
		counts[platform] = count
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("iterate slot counts", err)
	}
	return counts, nil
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
