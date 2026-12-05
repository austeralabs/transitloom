CREATE SCHEMA license;

-- Every license ever installed; only the newest applies.
CREATE TABLE license.installed (
    id uuid PRIMARY KEY,
    token text NOT NULL,
    installed_at timestamptz NOT NULL
);
