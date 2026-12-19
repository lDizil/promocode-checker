-- name: AcquireBaseMerchantsSeedLock :exec
SELECT pg_advisory_xact_lock(hashtext('seed_base_merchants'));

-- name: SeedBaseMerchantIfMissing :execrows
INSERT INTO merchants (id, name, site_url, description, category, featured, how_to_apply)
SELECT
    sqlc.arg(id)::uuid,
    sqlc.arg(name)::text,
    sqlc.arg(site_url)::text,
    sqlc.narg(description)::text,
    sqlc.narg(category)::text,
    sqlc.arg(featured)::boolean,
    sqlc.narg(how_to_apply)::text[]
WHERE NOT EXISTS (
    SELECT 1
    FROM merchants AS m
    WHERE m.id = sqlc.arg(id)::uuid
       OR normalize_search_text(m.name) = normalize_search_text(sqlc.arg(name)::text)
       OR lower(regexp_replace(m.site_url, '^https?://(?:www\.)?([^/?#:]+).*$', '\1', 'i'))
          = lower(regexp_replace(sqlc.arg(site_url)::text, '^https?://(?:www\.)?([^/?#:]+).*$', '\1', 'i'))
)
ON CONFLICT (id) DO NOTHING;
