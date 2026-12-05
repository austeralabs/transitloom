CREATE SCHEMA cities;

-- A city: its API key, the transit modes it serves, and what the running engine reported.
CREATE TABLE cities.cities (
    id uuid PRIMARY KEY,
    name text NOT NULL UNIQUE,
    api_key_hash text NOT NULL UNIQUE,
    engine_url text NOT NULL,
    allowed_modes text[] NOT NULL,
    requests_per_minute integer NOT NULL DEFAULT 600,
    -- The modes the running engine has data for; NULL until the first release says.
    published_modes text[],
    -- The running engine's ids of lines that carry cars, and of lines whose times are approximate.
    car_routes text[] NOT NULL DEFAULT '{}',
    approximate_routes text[] NOT NULL DEFAULT '{}',
    -- The lower-case host the panel is served on.
    site_host text UNIQUE,
    -- The map a city's first publish uses.
    map_path text,
    created_at timestamptz NOT NULL DEFAULT now()
);
