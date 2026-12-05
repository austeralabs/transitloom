CREATE SCHEMA publishing;

-- One engine build of a city. Exactly one release per city is active; the others are kept for rollback.
CREATE TABLE publishing.releases (
    id uuid PRIMARY KEY,
    -- No foreign key: cities live in another module's schema.
    city_id uuid NOT NULL,
    created_at timestamptz NOT NULL,
    engine_name text NOT NULL,
    -- Empty until the engine is switched to.
    engine_url text NOT NULL DEFAULT '',
    map_path text NOT NULL,
    status text NOT NULL CHECK (status IN ('publishing', 'active', 'superseded', 'failed', 'rolled_back')),
    error text NOT NULL DEFAULT '',
    -- Set after a rollback: scheduled refreshes must not publish the data just backed away from.
    pinned boolean NOT NULL DEFAULT false,
    excluded_feeds text[] NOT NULL DEFAULT '{}',
    -- The feed files in the order the engine reads them: [{"name", "sha256"}].
    feeds jsonb NOT NULL DEFAULT '[]',
    -- Routing comparison against the previous engine; NULL when there was none to compare with.
    impact jsonb
);
CREATE INDEX releases_city_status ON publishing.releases (city_id, status);

-- Something an operator should look at. city_id is NULL for messages about the install itself.
CREATE TABLE publishing.alerts (
    id uuid PRIMARY KEY,
    city_id uuid,
    at timestamptz NOT NULL,
    message text NOT NULL
);
CREATE INDEX alerts_city_at ON publishing.alerts (city_id, at);
