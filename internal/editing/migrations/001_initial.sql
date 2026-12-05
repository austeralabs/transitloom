CREATE SCHEMA editing;

-- Corrections the panel made to a feed. A row is a corrected or added row of a GTFS file, keyed by the file's
-- own id (or the stop time or shape key), or a flag in the pseudo file "_repairs" that says what the build
-- does beyond the rows. Values are a JSON object of column to value (flags use "{}"; car choices a JSON string).
-- No foreign key: feeds live in another module's schema.
CREATE TABLE editing.edits (
    feed_id uuid NOT NULL,
    file text NOT NULL,
    row_id text NOT NULL,
    values jsonb NOT NULL,
    PRIMARY KEY (feed_id, file, row_id)
);
