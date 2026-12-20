CREATE TABLE IF NOT EXISTS games (
    id text PRIMARY KEY,
    club_id text NOT NULL,
    number integer NOT NULL CHECK (number > 0),
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    state jsonb NOT NULL,
    UNIQUE (club_id, number)
);

ALTER TABLE games ADD COLUMN IF NOT EXISTS deleted_at timestamptz;

-- Existing club_id is the local judge's isolation boundary. A workspace can
-- manage several club profiles. Composite references keep it isolated.
CREATE TABLE IF NOT EXISTS clubs (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    workspace text NOT NULL,
    alias text NOT NULL UNIQUE,
    name text NOT NULL,
    city text NOT NULL DEFAULT '',
    description text NOT NULL DEFAULT '',
    UNIQUE (workspace,id)
);

CREATE TABLE IF NOT EXISTS players (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    workspace text NOT NULL,
    alias text NOT NULL UNIQUE,
    name text NOT NULL,
    city text NOT NULL DEFAULT '',
    club_id text,
    FOREIGN KEY (workspace,club_id) REFERENCES clubs(workspace,id)
);

CREATE TABLE IF NOT EXISTS events (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    workspace text NOT NULL,
    club_id text NOT NULL,
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('ratings','tournaments')),
    method text NOT NULL CHECK (method IN ('sum','average','weighted')),
    minimum integer NOT NULL DEFAULT 0 CHECK (minimum >= 0),
    rounds integer NOT NULL DEFAULT 0,
    roster text[] NOT NULL DEFAULT '{}',
    is_default boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace,id),
    FOREIGN KEY (workspace,club_id) REFERENCES clubs(workspace,id)
);
CREATE UNIQUE INDEX IF NOT EXISTS events_default ON events(workspace) WHERE is_default;

-- One-time backfill also covers soft-deleted games and reserves their numbers.
INSERT INTO clubs(id,workspace,alias,name)
SELECT DISTINCT club_id,club_id,
 CASE WHEN club_id='local' THEN 'innomafia' ELSE 'club_'||left(md5(club_id),16) END,
 CASE WHEN club_id='local' THEN 'Innopolis Mafia Club' ELSE 'Мой клуб' END
FROM games ON CONFLICT (id) DO NOTHING;
INSERT INTO events(workspace,club_id,name,kind,method,is_default)
SELECT DISTINCT club_id,club_id,'Клубные игры','ratings','weighted',true FROM games
ON CONFLICT DO NOTHING;
ALTER TABLE games ADD COLUMN IF NOT EXISTS event_id text;
ALTER TABLE games ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now();
UPDATE games g SET event_id=e.id FROM events e
WHERE g.event_id IS NULL AND e.workspace=g.club_id AND e.is_default;
ALTER TABLE games ALTER COLUMN event_id SET NOT NULL;
ALTER TABLE games DROP CONSTRAINT IF EXISTS games_club_id_number_key;
CREATE UNIQUE INDEX IF NOT EXISTS games_event_number ON games(event_id,number);
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='games'::regclass AND conname='games_event_fk') THEN
        ALTER TABLE games ADD CONSTRAINT games_event_fk FOREIGN KEY(club_id,event_id) REFERENCES events(workspace,id);
    END IF;
END $$;
