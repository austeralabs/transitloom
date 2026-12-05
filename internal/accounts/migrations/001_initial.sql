CREATE SCHEMA accounts;

-- A panel user. Editors see only the feeds in feed_ids; admins see the whole city.
CREATE TABLE accounts.users (
    id uuid PRIMARY KEY,
    city_id uuid NOT NULL,
    email text NOT NULL UNIQUE CHECK (email = lower(email)),
    role text NOT NULL CHECK (role IN ('admin', 'editor')),
    feed_ids uuid[] NOT NULL DEFAULT '{}',
    -- pbkdf2-sha256$<iterations>$<salt>$<hash>
    password_hash text NOT NULL,
    failed_logins integer NOT NULL DEFAULT 0,
    locked_until timestamptz,
    disabled boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX users_city_id_idx ON accounts.users (city_id);

-- A signed-in session. Only the SHA-256 of the cookie's token is stored.
CREATE TABLE accounts.sessions (
    token_hash text PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES accounts.users (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sessions_user_id_idx ON accounts.sessions (user_id);

-- Who changed what. Rows are only ever added.
CREATE TABLE accounts.audit (
    id uuid PRIMARY KEY,
    city_id uuid NOT NULL,
    at timestamptz NOT NULL DEFAULT now(),
    actor text NOT NULL,
    feed_id uuid,
    action text NOT NULL,
    subject text NOT NULL DEFAULT '',
    details jsonb
);

CREATE INDEX audit_city_feed_at_idx ON accounts.audit (city_id, feed_id, at);
