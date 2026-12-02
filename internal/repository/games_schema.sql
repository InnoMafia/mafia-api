CREATE TABLE IF NOT EXISTS games (
    id text PRIMARY KEY,
    club_id text NOT NULL,
    number integer NOT NULL CHECK (number > 0),
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    state jsonb NOT NULL,
    UNIQUE (club_id, number)
);

ALTER TABLE games ADD COLUMN IF NOT EXISTS deleted_at timestamptz;
