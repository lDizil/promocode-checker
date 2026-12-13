-- name: CreateGuestSession :one
INSERT INTO guest_sessions (
    token_hash,
    created_at,
    last_seen_at,
    token_rotated_at,
    expires_at
)
VALUES (
    sqlc.arg(token_hash),
    sqlc.arg(now),
    sqlc.arg(now),
    sqlc.arg(now),
    sqlc.arg(expires_at)
)
RETURNING id, created_at, last_seen_at, token_rotated_at, expires_at, prev_token_expires_at;

-- name: GetGuestSessionByTokenHash :one
SELECT id, created_at, last_seen_at, token_rotated_at, expires_at, prev_token_expires_at, matched_prev
FROM (
    SELECT gs.id, gs.created_at, gs.last_seen_at, gs.token_rotated_at, gs.expires_at, gs.prev_token_expires_at,
           false::boolean AS matched_prev
    FROM guest_sessions AS gs
    WHERE gs.token_hash = sqlc.arg(token_hash)
      AND gs.expires_at > sqlc.arg(now)
    UNION ALL
    SELECT gs.id, gs.created_at, gs.last_seen_at, gs.token_rotated_at, gs.expires_at, gs.prev_token_expires_at,
           true::boolean AS matched_prev
    FROM guest_sessions AS gs
    WHERE gs.prev_token_hash IS NOT NULL
      AND gs.prev_token_hash = sqlc.arg(token_hash)
      AND gs.prev_token_expires_at > sqlc.arg(now)
      AND gs.expires_at > sqlc.arg(now)
) AS matched
LIMIT 1;

-- name: TouchGuestSession :one
UPDATE guest_sessions
SET last_seen_at = GREATEST(last_seen_at, sqlc.arg(now)::timestamptz),
    expires_at = GREATEST(expires_at, sqlc.arg(expires_at)::timestamptz),
    prev_token_hash = CASE
        WHEN sqlc.arg(clear_prev)::boolean AND prev_token_expires_at <= sqlc.arg(now)::timestamptz THEN NULL
        ELSE prev_token_hash
    END,
    prev_token_expires_at = CASE
        WHEN sqlc.arg(clear_prev)::boolean AND prev_token_expires_at <= sqlc.arg(now)::timestamptz THEN NULL
        ELSE prev_token_expires_at
    END
WHERE id = sqlc.arg(id)
  AND expires_at > sqlc.arg(now)::timestamptz
RETURNING id, created_at, last_seen_at, token_rotated_at, expires_at, prev_token_expires_at;

-- name: RotateGuestSessionToken :one
UPDATE guest_sessions
SET prev_token_hash = token_hash,
    prev_token_expires_at = sqlc.arg(prev_expires_at),
    token_hash = sqlc.arg(new_token_hash),
    token_rotated_at = sqlc.arg(now),
    last_seen_at = sqlc.arg(now),
    expires_at = sqlc.arg(expires_at)
WHERE id = sqlc.arg(id)
  AND token_hash = sqlc.arg(current_token_hash)
  AND expires_at > sqlc.arg(now)
RETURNING id, created_at, last_seen_at, token_rotated_at, expires_at, prev_token_expires_at;

-- name: DeleteExpiredGuestSessions :execrows
DELETE FROM guest_sessions AS target
WHERE target.id IN (
    SELECT gs.id
    FROM guest_sessions AS gs
    WHERE gs.expires_at < sqlc.arg(cutoff)
    ORDER BY gs.expires_at
    LIMIT sqlc.arg(batch_limit)::integer
    FOR UPDATE SKIP LOCKED
);
