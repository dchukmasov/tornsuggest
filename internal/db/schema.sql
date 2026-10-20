CREATE TABLE IF NOT EXISTS tasks (
    id bigserial PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    type text NOT NULL CHECK (type IN (
        'sync_own_profile',
        'sync_own_bazaar',
        'sync_bazaar_sells',
        'fetch_torn_itemmarket',
        'fetch_weav3r_book',
        'suggest'
    )),
    item_id bigint,
    status text NOT NULL CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),
    claimed_at timestamptz,
    claim_owner text,
    last_error text,
    finished_at timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS tasks_one_open_per_item
    ON tasks (type, item_id)
    WHERE status IN ('pending', 'running') AND item_id IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS tasks_one_open_null_item
    ON tasks (type)
    WHERE status IN ('pending', 'running') AND item_id IS NULL;

CREATE INDEX IF NOT EXISTS tasks_type_item_finished
    ON tasks (type, item_id, finished_at DESC);

CREATE TABLE IF NOT EXISTS api_calls (
    id bigserial PRIMARY KEY,
    provider text NOT NULL CHECK (provider IN ('torn', 'weav3r')),
    method text NOT NULL,
    path text NOT NULL,
    item_id bigint,
    requested_at timestamptz NOT NULL,
    http_status integer,
    outcome text NOT NULL CHECK (outcome IN ('ok', 'http_error', 'rate_limited', 'network')),
    response_body jsonb,
    response_headers jsonb,
    task_id bigint REFERENCES tasks (id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS api_calls_provider_requested
    ON api_calls (provider, requested_at);

CREATE TABLE IF NOT EXISTS items (
    item_id bigint PRIMARY KEY,
    name text NOT NULL,
    category text NOT NULL DEFAULT '',
    last_seen_listed_at timestamptz,
    currently_listed boolean NOT NULL DEFAULT false,
    list_price bigint,
    list_qty bigint,
    listing_observed_at timestamptz
);

CREATE TABLE IF NOT EXISTS bazaar_state (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    is_open boolean,
    observed_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS listing_spans (
    item_id bigint PRIMARY KEY REFERENCES items (item_id) ON DELETE CASCADE,
    price bigint NOT NULL,
    started_at timestamptz NOT NULL,
    age_is_lower_bound boolean NOT NULL
);

CREATE TABLE IF NOT EXISTS bazaar_sells (
    torn_log_id text PRIMARY KEY,
    sold_at timestamptz NOT NULL,
    item_id bigint NOT NULL,
    qty bigint NOT NULL,
    unit_price bigint NOT NULL
);

CREATE TABLE IF NOT EXISTS meta (
    key text PRIMARY KEY,
    value text NOT NULL
);

CREATE TABLE IF NOT EXISTS quote_snapshots (
    id bigserial PRIMARY KEY,
    item_id bigint NOT NULL,
    source text NOT NULL CHECK (source IN ('weav3r_book', 'torn_itemmarket')),
    observed_at timestamptz NOT NULL,
    source_as_of timestamptz,
    api_call_id bigint NOT NULL REFERENCES api_calls (id),
    best_ask bigint,
    best_qty bigint,
    second_ask bigint,
    second_qty bigint,
    median bigint,
    depth jsonb,
    fresh_listing_count bigint,
    outlier_count bigint,
    seller_count bigint
);

CREATE INDEX IF NOT EXISTS quote_snapshots_item_source_observed
    ON quote_snapshots (item_id, source, observed_at DESC);

CREATE TABLE IF NOT EXISTS suggestion_runs (
    id bigserial PRIMARY KEY,
    started_at timestamptz NOT NULL,
    finished_at timestamptz,
    model text NOT NULL,
    context_as_of timestamptz,
    status text NOT NULL CHECK (status IN ('succeeded', 'failed')),
    context jsonb,
    error text
);

CREATE TABLE IF NOT EXISTS suggestions (
    run_id bigint NOT NULL REFERENCES suggestion_runs (id) ON DELETE CASCADE,
    item_id bigint NOT NULL,
    previous_price bigint NOT NULL,
    new_price bigint,
    kind text NOT NULL CHECK (kind IN ('changed', 'unchanged', 'omitted')),
    reason text NOT NULL,
    PRIMARY KEY (run_id, item_id)
);
