BEGIN;

CREATE TABLE guest_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_digest bytea NOT NULL UNIQUE CHECK (octet_length(token_digest) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at)
);

CREATE INDEX guest_sessions_expiry_idx ON guest_sessions (expires_at);

CREATE TABLE submissions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    guest_session_id uuid REFERENCES guest_sessions (id) ON DELETE SET NULL,
    merchant_id uuid REFERENCES merchants (id),
    merchant_name text NOT NULL CHECK (btrim(merchant_name) <> ''),
    code text NOT NULL CHECK (char_length(btrim(code)) BETWEEN 3 AND 32),
    value_text text NOT NULL CHECK (btrim(value_text) <> ''),
    first_order_only boolean NOT NULL,
    min_order numeric CHECK (min_order >= 0 AND min_order < 'Infinity'::numeric),
    categories_note text,
    app_only boolean NOT NULL,
    expires_on date,
    source_kind text NOT NULL CHECK (source_kind IN ('telegram', 'email', 'site', 'blogger', 'other')),
    source_url text,
    self_checked boolean NOT NULL,
    not_personal boolean NOT NULL CHECK (not_personal),
    moderation_status text NOT NULL DEFAULT 'pending'
        CHECK (moderation_status IN ('pending', 'published', 'rejected')),
    published_offer_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    moderated_at timestamptz,
    UNIQUE (id, merchant_id),
    FOREIGN KEY (published_offer_id, merchant_id) REFERENCES offers (id, merchant_id),
    CONSTRAINT submissions_publication_link CHECK (
        (moderation_status = 'published' AND merchant_id IS NOT NULL AND published_offer_id IS NOT NULL)
        OR (moderation_status <> 'published' AND published_offer_id IS NULL)
    ),
    CONSTRAINT submissions_moderation_time CHECK (
        (moderation_status = 'pending' AND moderated_at IS NULL)
        OR (moderation_status <> 'pending' AND moderated_at IS NOT NULL AND moderated_at >= created_at)
    )
);

CREATE INDEX submissions_moderation_queue_idx ON submissions (moderation_status, created_at);
CREATE INDEX submissions_merchant_idx ON submissions (merchant_id) WHERE merchant_id IS NOT NULL;
CREATE INDEX submissions_published_offer_idx ON submissions (published_offer_id) WHERE published_offer_id IS NOT NULL;
CREATE INDEX submissions_guest_session_idx ON submissions (guest_session_id) WHERE guest_session_id IS NOT NULL;

CREATE TABLE offer_feedbacks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    offer_id uuid NOT NULL REFERENCES offers (id),
    offer_change_hash text NOT NULL CHECK (btrim(offer_change_hash) <> ''),
    guest_session_id uuid REFERENCES guest_sessions (id) ON DELETE SET NULL,
    verdict text NOT NULL CHECK (verdict IN ('worked', 'failed')),
    reason text CHECK (reason IS NULL OR verdict = 'failed'),
    comment text CHECK (char_length(comment) <= 200),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (offer_id, offer_change_hash, guest_session_id)
);

CREATE INDEX offer_feedbacks_recent_idx ON offer_feedbacks (offer_id, offer_change_hash, created_at DESC);
CREATE INDEX offer_feedbacks_guest_session_idx ON offer_feedbacks (guest_session_id) WHERE guest_session_id IS NOT NULL;

CREATE TABLE check_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id uuid NOT NULL REFERENCES merchants (id),
    offer_id uuid,
    submission_id uuid,
    target_change_hash text CHECK (btrim(target_change_hash) <> ''),
    code text CHECK (btrim(code) <> ''),
    context jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(context) = 'object'),
    dedupe_key bytea CHECK (octet_length(dedupe_key) = 32),
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'completed', 'cancelled')),
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    FOREIGN KEY (offer_id, merchant_id) REFERENCES offers (id, merchant_id),
    FOREIGN KEY (submission_id, merchant_id) REFERENCES submissions (id, merchant_id),
    CONSTRAINT check_requests_target CHECK (num_nonnulls(offer_id, submission_id) <= 1),
    CONSTRAINT check_requests_code_or_offer CHECK (code IS NOT NULL OR offer_id IS NOT NULL),
    CONSTRAINT check_requests_target_version CHECK (
        (offer_id IS NOT NULL OR submission_id IS NOT NULL) = (target_change_hash IS NOT NULL)
    ),
    CONSTRAINT check_requests_finish_time CHECK (
        (status IN ('queued', 'running') AND finished_at IS NULL)
        OR (status IN ('completed', 'cancelled') AND finished_at IS NOT NULL AND finished_at >= created_at)
    )
);

CREATE INDEX check_requests_merchant_idx ON check_requests (merchant_id);
CREATE INDEX check_requests_offer_idx ON check_requests (offer_id, target_change_hash) WHERE offer_id IS NOT NULL;
CREATE INDEX check_requests_submission_idx ON check_requests (submission_id) WHERE submission_id IS NOT NULL;
CREATE UNIQUE INDEX check_requests_active_dedupe_uidx ON check_requests (merchant_id, dedupe_key)
    WHERE dedupe_key IS NOT NULL AND status IN ('queued', 'running');

CREATE TABLE check_request_guests (
    request_id uuid NOT NULL REFERENCES check_requests (id) ON DELETE CASCADE,
    guest_session_id uuid NOT NULL REFERENCES guest_sessions (id) ON DELETE CASCADE,
    PRIMARY KEY (request_id, guest_session_id)
);

CREATE INDEX check_request_guests_session_idx ON check_request_guests (guest_session_id);

CREATE TABLE check_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    request_id uuid NOT NULL REFERENCES check_requests (id),
    method text NOT NULL CHECK (method IN ('api', 'cart_test', 'manual')),
    farm_job_id text UNIQUE CHECK (btrim(farm_job_id) <> ''),
    outcome text CHECK (outcome IN ('applied', 'confirmed', 'rejected', 'inconclusive')),
    context jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(context) = 'object'),
    reason_code text,
    discount_minor bigint,
    currency text,
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    CONSTRAINT check_attempts_finish_time CHECK (
        (outcome IS NULL AND finished_at IS NULL)
        OR (outcome IS NOT NULL AND finished_at IS NOT NULL AND finished_at >= started_at)
    ),
    CONSTRAINT check_attempts_discount_requires_application CHECK (
        CASE WHEN outcome = 'applied' THEN
            discount_minor IS NOT NULL AND discount_minor > 0
            AND currency IS NOT NULL AND currency ~ '^[A-Z]{3}$'
        ELSE discount_minor IS NULL AND currency IS NULL END
    ),
    CONSTRAINT check_attempts_context_for_conclusive_result CHECK (
        outcome NOT IN ('applied', 'confirmed', 'rejected') OR context <> '{}'::jsonb
    ),
    CONSTRAINT check_attempts_confirmation_method CHECK (outcome <> 'confirmed' OR method <> 'cart_test'),
    CONSTRAINT check_attempts_reason_matches_outcome CHECK (
        CASE outcome
            WHEN 'rejected' THEN reason_code IS NOT NULL AND reason_code IN (
                'expired', 'min_order', 'products', 'new_customers', 'not_stackable', 'smaller_discount',
                'offer_ended', 'card_rejected', 'ineligible', 'region_unavailable', 'other'
            )
            WHEN 'inconclusive' THEN reason_code IS NOT NULL AND reason_code IN (
                'captcha', 'session_banned', 'needs_reauth', 'no_healthy_session', 'timeout',
                'shop_unavailable', 'internal_error', 'cancelled'
            )
            ELSE reason_code IS NULL
        END
    )
);

CREATE INDEX check_attempts_request_idx ON check_attempts (request_id, finished_at DESC);
CREATE UNIQUE INDEX check_attempts_one_running_uidx ON check_attempts (request_id) WHERE outcome IS NULL;

COMMIT;
