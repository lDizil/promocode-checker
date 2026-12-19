-- name: AcquireBaseMerchantsSeedLock :exec
SELECT pg_advisory_xact_lock(hashtext('seed_base_merchants'));

-- name: SeedBaseMerchantIfMissing :execrows
INSERT INTO merchants (id, slug, name, site_url, description, category, featured, how_to_apply)
SELECT
    sqlc.arg(id)::uuid,
    CASE
        WHEN NOT EXISTS (SELECT 1 FROM merchants AS existing WHERE existing.slug = sqlc.arg(slug)::text)
            THEN sqlc.arg(slug)::text
    END,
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
       OR m.slug = sqlc.arg(slug)::text
       OR normalize_search_text(m.name) = normalize_search_text(sqlc.arg(name)::text)
       OR lower(regexp_replace(m.site_url, '^https?://(?:www\.)?([^/?#:]+).*$', '\1', 'i'))
          = lower(regexp_replace(sqlc.arg(site_url)::text, '^https?://(?:www\.)?([^/?#:]+).*$', '\1', 'i'))
)
ON CONFLICT (id) DO NOTHING;

-- name: BackfillBaseMerchantSlugIfMissing :execrows
UPDATE merchants AS m
SET slug = sqlc.arg(slug)::text
WHERE m.id = (
    SELECT candidate.id
    FROM merchants AS candidate
    WHERE candidate.slug IS NULL
      AND (
          candidate.id = sqlc.arg(id)::uuid
          OR normalize_search_text(candidate.name) = normalize_search_text(sqlc.arg(name)::text)
          OR lower(regexp_replace(candidate.site_url, '^https?://(?:www\.)?([^/?#:]+).*$', '\1', 'i'))
             = lower(regexp_replace(sqlc.arg(site_url)::text, '^https?://(?:www\.)?([^/?#:]+).*$', '\1', 'i'))
      )
    ORDER BY (candidate.id = sqlc.arg(id)::uuid) DESC, (candidate.archived_at IS NULL) DESC, candidate.id ASC
    LIMIT 1
)
  AND NOT EXISTS (
      SELECT 1 FROM merchants AS existing WHERE existing.slug = sqlc.arg(slug)::text
  );
