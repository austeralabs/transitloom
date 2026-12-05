CREATE SCHEMA approval;

-- An agency editor's request for the city administrator to review and publish draft changes.
CREATE TABLE approval.requests (
    id uuid PRIMARY KEY,
    city_id uuid NOT NULL,
    requested_by text NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT now(),
    feed_names text[] NOT NULL DEFAULT '{}',
    note text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('pending', 'approved', 'rejected')),
    decided_by text,
    decided_at timestamptz,
    review_note text,
    release_id text,
    error text
);

CREATE INDEX requests_city_status_at_idx ON approval.requests (city_id, status, requested_at);
