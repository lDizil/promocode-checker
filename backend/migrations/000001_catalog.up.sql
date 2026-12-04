BEGIN;

CREATE TABLE categories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug text NOT NULL UNIQUE CHECK (slug <> ''),
    name text NOT NULL CHECK (btrim(name) <> '')
);

CREATE TABLE merchants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    category_id uuid NOT NULL REFERENCES categories (id),
    slug text NOT NULL UNIQUE CHECK (slug <> ''),
    name text NOT NULL CHECK (btrim(name) <> ''),
    site_url text NOT NULL,
    logo_url text,
    featured boolean NOT NULL DEFAULT false,
    visibility text NOT NULL DEFAULT 'hidden'
        CHECK (visibility IN ('visible', 'hidden', 'archived')),
    verification_enabled boolean NOT NULL DEFAULT false,
    verification_method text CHECK (verification_method IN ('api', 'cart_test', 'manual')),
    how_to_apply text[] NOT NULL DEFAULT '{}',
    faq jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(faq) = 'array'),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (NOT verification_enabled OR verification_method IS NOT NULL)
);

CREATE INDEX merchants_category_idx ON merchants (category_id);

CREATE TABLE offers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id uuid NOT NULL REFERENCES merchants (id),
    category_id uuid NOT NULL REFERENCES categories (id),
    type text NOT NULL
        CHECK (type IN ('promo_code', 'sale', 'cashback', 'free_credit', 'free_tier', 'trial', 'student', 'startup')),
    title text NOT NULL CHECK (btrim(title) <> ''),
    description_short text,
    mechanic_text text,
    code text,
    value_kind text NOT NULL CHECK (value_kind IN ('fixed', 'percent', 'credit', 'quota')),
    value_amount numeric NOT NULL CHECK (value_amount > '-Infinity'::numeric AND value_amount < 'Infinity'::numeric),
    value_currency text CHECK (value_currency ~ '^[A-Z]{3}$'),
    value_duration_days integer CHECK (value_duration_days > 0),
    value_label text,
    conditions jsonb NOT NULL CHECK (jsonb_typeof(conditions) = 'object'),
    availability jsonb CHECK (jsonb_typeof(availability) = 'object'),
    eligibility jsonb CHECK (jsonb_typeof(eligibility) = 'object'),
    after_end text,
    gotchas text[] NOT NULL DEFAULT '{}',
    how_to_get jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(how_to_get) = 'array'),
    audience text[] NOT NULL DEFAULT '{individual}'
        CHECK (audience <@ ARRAY['individual', 'student', 'business']),
    source_kind text NOT NULL
        CHECK (source_kind IN ('partner_api', 'official_page', 'partner_channel', 'user_submission')),
    source_name text,
    source_url text,
    -- Стабильный идентификатор оффера с префиксом поставщика, не id из фида сам по себе.
    source_ref text CHECK (btrim(source_ref) <> ''),
    source_seen_at timestamptz,
    target_url text NOT NULL,
    ad_marking jsonb CHECK (jsonb_typeof(ad_marking) = 'object'),
    lifecycle text NOT NULL DEFAULT 'active' CHECK (lifecycle IN ('active', 'changed', 'expired', 'ended')),
    starts_at timestamptz,
    expires_at timestamptz,
    ended_at timestamptz,
    changed_note text,
    change_hash text NOT NULL CHECK (btrim(change_hash) <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, merchant_id),
    CONSTRAINT offers_code_matches_type CHECK (
        (type = 'promo_code' AND code IS NOT NULL AND btrim(code) <> '')
        OR (type <> 'promo_code' AND code IS NULL)
    ),
    CONSTRAINT offers_valid_period CHECK (expires_at >= starts_at)
);

CREATE INDEX offers_merchant_code_idx ON offers (merchant_id, upper(code));
CREATE INDEX offers_category_lifecycle_idx ON offers (category_id, lifecycle);
CREATE UNIQUE INDEX offers_source_ref_uidx ON offers (merchant_id, source_kind, source_ref)
    WHERE source_ref IS NOT NULL;

CREATE TABLE offer_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    offer_id uuid NOT NULL REFERENCES offers (id),
    event_at timestamptz NOT NULL DEFAULT now(),
    title text NOT NULL CHECK (btrim(title) <> ''),
    description text
);

CREATE INDEX offer_history_timeline_idx ON offer_history (offer_id, event_at DESC, id DESC);

COMMIT;
