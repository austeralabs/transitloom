CREATE SCHEMA feeds;

-- A GTFS source of a city, such as "bus" or "metro". Names are unique within a city.
CREATE TABLE feeds.feeds (
    id uuid PRIMARY KEY,
    -- No foreign key: cities live in another module's schema.
    city_id uuid NOT NULL,
    name text NOT NULL,
    -- The live-data address the feed's vehicles are read from; NULL when none.
    realtime_url text,
    -- The hash of the key that the agency's vehicle devices push positions with.
    vehicle_key_hash text UNIQUE,
    -- When the panel's corrections were last undone, so earlier panel builds never come back.
    corrections_dropped_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (city_id, name)
);

-- One attempt to bring in a feed. Rejected attempts are kept: they are the quality history.
CREATE TABLE feeds.checks (
    id uuid PRIMARY KEY,
    feed_id uuid NOT NULL REFERENCES feeds.feeds (id) ON DELETE CASCADE,
    -- An http(s) address, a local path, or "panel", "blank" or "upload" (see the Go constants).
    source text NOT NULL,
    sha256 text,
    -- Relative to the feeds directory. Set whenever the validator could read the file.
    stored_path text,
    size_bytes bigint,
    checked_for_date date NOT NULL,
    checked_at timestamptz NOT NULL,
    status text NOT NULL CHECK (status IN ('accepted', 'rejected')),
    rejection_code text,
    service_start date,
    service_end date,
    -- The validator's notices: [{code, severity, count, samples}].
    findings jsonb NOT NULL DEFAULT '[]'
);
CREATE INDEX checks_feed_checked ON feeds.checks (feed_id, checked_at);
CREATE INDEX checks_sha256 ON feeds.checks (sha256);

-- A live service alert shown in GTFS-Realtime and on matching routes.
CREATE TABLE feeds.service_alerts (
    id uuid PRIMARY KEY,
    -- No foreign key: cities live in another module's schema.
    city_id uuid NOT NULL,
    feed_id uuid NOT NULL REFERENCES feeds.feeds (id) ON DELETE CASCADE,
    title text NOT NULL,
    description text,
    effect text NOT NULL,
    route_id text,
    stop_id text,
    created_at timestamptz NOT NULL DEFAULT now(),
    ends_at timestamptz
);
CREATE INDEX service_alerts_feed ON feeds.service_alerts (feed_id, created_at);
CREATE INDEX service_alerts_city ON feeds.service_alerts (city_id, ends_at);
