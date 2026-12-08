-- name: GetUserByAuthSubject :one
SELECT id, auth_subject, role
FROM users
WHERE auth_subject = sqlc.arg(auth_subject);

-- name: LockMerchantForUpdate :one
SELECT id, archived_at
FROM merchants
WHERE id = sqlc.arg(id)
FOR UPDATE;

-- name: GetAdminMerchant :one
SELECT m.id, m.name, m.site_url, m.description, m.archived_at,
       (CASE
           WHEN m.archived_at IS NOT NULL THEN 'archived'
           WHEN NOT COALESCE(fv.enabled, true) THEN 'hidden'
           ELSE 'visible'
       END)::text AS visibility_status,
       (m.archived_at IS NULL AND COALESCE(fv.enabled, true))::boolean AS visible,
       (m.archived_at IS NULL AND COALESCE(fv.enabled, true) AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS fg
           WHERE fg.scope = 'global' AND fg.flag = 'visible' AND NOT fg.enabled
       ))::boolean AS effective_visible,
       (m.archived_at IS NULL AND COALESCE(fcb.enabled, true) AND COALESCE(fac.enabled, true))::boolean AS verification_enabled,
       (m.archived_at IS NULL AND COALESCE(fcb.enabled, true) AND COALESCE(fac.enabled, true) AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS fg
           WHERE fg.scope = 'global' AND fg.flag IN ('check_button', 'auto_check') AND NOT fg.enabled
       ))::boolean AS effective_verification_enabled,
       (SELECT count(*) FROM promo_codes AS p WHERE p.merchant_id = m.id)::bigint AS promo_code_count,
       (SELECT count(*)
        FROM promo_checks AS pc
        JOIN promo_codes AS p ON p.id = pc.promo_code_id
        WHERE p.merchant_id = m.id)::bigint AS promo_check_count
FROM merchants AS m
LEFT JOIN feature_flags AS fv
    ON fv.scope = 'merchant' AND fv.scope_id = m.id AND fv.flag = 'visible'
LEFT JOIN feature_flags AS fcb
    ON fcb.scope = 'merchant' AND fcb.scope_id = m.id AND fcb.flag = 'check_button'
LEFT JOIN feature_flags AS fac
    ON fac.scope = 'merchant' AND fac.scope_id = m.id AND fac.flag = 'auto_check'
WHERE m.id = sqlc.arg(id);

-- name: ListAdminMerchants :many
SELECT m.id, m.name, m.site_url, m.description, m.archived_at,
       (CASE
           WHEN m.archived_at IS NOT NULL THEN 'archived'
           WHEN NOT COALESCE(fv.enabled, true) THEN 'hidden'
           ELSE 'visible'
       END)::text AS visibility_status,
       (m.archived_at IS NULL AND COALESCE(fv.enabled, true))::boolean AS visible,
       (m.archived_at IS NULL AND COALESCE(fv.enabled, true) AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS fg
           WHERE fg.scope = 'global' AND fg.flag = 'visible' AND NOT fg.enabled
       ))::boolean AS effective_visible,
       (m.archived_at IS NULL AND COALESCE(fcb.enabled, true) AND COALESCE(fac.enabled, true))::boolean AS verification_enabled,
       (m.archived_at IS NULL AND COALESCE(fcb.enabled, true) AND COALESCE(fac.enabled, true) AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS fg
           WHERE fg.scope = 'global' AND fg.flag IN ('check_button', 'auto_check') AND NOT fg.enabled
       ))::boolean AS effective_verification_enabled,
       (SELECT count(*) FROM promo_codes AS p WHERE p.merchant_id = m.id)::bigint AS promo_code_count,
       (SELECT count(*)
        FROM promo_checks AS pc
        JOIN promo_codes AS p ON p.id = pc.promo_code_id
        WHERE p.merchant_id = m.id)::bigint AS promo_check_count
FROM merchants AS m
LEFT JOIN feature_flags AS fv
    ON fv.scope = 'merchant' AND fv.scope_id = m.id AND fv.flag = 'visible'
LEFT JOIN feature_flags AS fcb
    ON fcb.scope = 'merchant' AND fcb.scope_id = m.id AND fcb.flag = 'check_button'
LEFT JOIN feature_flags AS fac
    ON fac.scope = 'merchant' AND fac.scope_id = m.id AND fac.flag = 'auto_check'
WHERE (
    sqlc.arg(status)::text = ''
    OR CASE
        WHEN m.archived_at IS NOT NULL THEN 'archived'
        WHEN NOT COALESCE(fv.enabled, true) THEN 'hidden'
        ELSE 'visible'
    END = sqlc.arg(status)::text
)
  AND (
    sqlc.narg(verification_enabled)::boolean IS NULL
    OR (m.archived_at IS NULL AND COALESCE(fcb.enabled, true) AND COALESCE(fac.enabled, true))
       = sqlc.narg(verification_enabled)::boolean
)
  AND (
    sqlc.arg(search)::text = ''
    OR strpos(lower(m.name), lower(sqlc.arg(search)::text)) > 0
    OR strpos(lower(m.site_url), lower(sqlc.arg(search)::text)) > 0
)
ORDER BY m.name, m.id
LIMIT sqlc.arg(page_size)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: UpsertMerchantVisibilityFlag :exec
INSERT INTO feature_flags (scope, scope_id, flag, enabled)
VALUES ('merchant', sqlc.arg(id), 'visible', sqlc.arg(visible))
ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled;

-- name: UpsertMerchantVerificationFlags :exec
INSERT INTO feature_flags (scope, scope_id, flag, enabled)
VALUES ('merchant', sqlc.arg(id), 'check_button', sqlc.arg(enabled)),
       ('merchant', sqlc.arg(id), 'auto_check', sqlc.arg(enabled))
ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled;

-- name: MarkMerchantArchived :exec
UPDATE merchants
SET archived_at = clock_timestamp()
WHERE id = sqlc.arg(id) AND archived_at IS NULL;

-- name: UpsertMerchantArchiveFlags :exec
INSERT INTO feature_flags (scope, scope_id, flag, enabled)
VALUES ('merchant', sqlc.arg(id), 'visible', false),
       ('merchant', sqlc.arg(id), 'check_button', false),
       ('merchant', sqlc.arg(id), 'auto_check', false)
ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled;

-- name: EnqueuePromoCheck :one
INSERT INTO promo_checks (promo_code_id, method, status)
SELECT p.id, 'api', 'queued'
FROM promo_codes AS p
WHERE p.id = sqlc.arg(promo_code_id)
RETURNING promo_checks.id, promo_checks.promo_code_id, promo_checks.method, promo_checks.status, promo_checks.created_at;
