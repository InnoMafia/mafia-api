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

ALTER TABLE players ADD COLUMN IF NOT EXISTS alias_available_at timestamptz;
ALTER TABLE clubs ADD COLUMN IF NOT EXISTS alias_available_at timestamptz;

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

ALTER TABLE games ADD COLUMN IF NOT EXISTS event_id text;
-- Only migrate legacy games that have never been assigned to an event.
INSERT INTO clubs(id,workspace,alias,name)
SELECT DISTINCT club_id,club_id,
 CASE WHEN club_id='local' THEN 'innomafia' ELSE 'club_'||left(md5(club_id),16) END,
 CASE WHEN club_id='local' THEN 'Innopolis Mafia Club' ELSE 'Мой клуб' END
FROM games WHERE event_id IS NULL ON CONFLICT (id) DO NOTHING;
INSERT INTO events(workspace,club_id,name,kind,method,is_default)
SELECT DISTINCT club_id,club_id,'Клубные игры','ratings','weighted',true FROM games WHERE event_id IS NULL
ON CONFLICT DO NOTHING;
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

CREATE TABLE IF NOT EXISTS accounts (
 player_id text PRIMARY KEY REFERENCES players(id),
 workspace text NOT NULL,
 email text NOT NULL,
 UNIQUE(workspace,email),
 salt bytea NOT NULL,
 digest bytea NOT NULL,
 admin boolean NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX IF NOT EXISTS initial_admin ON accounts(workspace) WHERE admin;
CREATE TABLE IF NOT EXISTS sessions (
 digest bytea PRIMARY KEY,
 player_id text NOT NULL REFERENCES accounts(player_id),
 expires_at timestamptz NOT NULL
);
ALTER TABLE clubs ADD COLUMN IF NOT EXISTS deleted_at timestamptz;
ALTER TABLE clubs ADD COLUMN IF NOT EXISTS owner_id text REFERENCES accounts(player_id);
CREATE TABLE IF NOT EXISTS event_staff (
 event_id text NOT NULL REFERENCES events(id),
 player_id text NOT NULL REFERENCES accounts(player_id),
 role text NOT NULL CONSTRAINT event_staff_roles CHECK (role IN ('judge','operator','organizer')),
 PRIMARY KEY(event_id,player_id,role)
);
-- Expand the original role constraint without changing existing assignments.
DO $$
BEGIN
 IF EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='event_staff'::regclass AND conname='event_staff_role_check') THEN
   ALTER TABLE event_staff DROP CONSTRAINT event_staff_role_check,
     ADD CONSTRAINT event_staff_roles CHECK (role IN ('judge','operator','organizer'));
 END IF;
END $$;
ALTER TABLE players ADD COLUMN IF NOT EXISTS club_judge boolean NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS applications (
 workspace text NOT NULL,
 scope text NOT NULL CHECK (scope IN ('club','rating','tournament')),
 target text NOT NULL,
 player_id text NOT NULL REFERENCES accounts(player_id),
 status text NOT NULL CHECK(status IN ('pending','accepted','rejected')),
 PRIMARY KEY(workspace,scope,target,player_id)
);
DO $$
BEGIN
 IF EXISTS (SELECT FROM pg_constraint WHERE conrelid='applications'::regclass
   AND conname='applications_scope_check' AND pg_get_constraintdef(oid) NOT LIKE '%rating%') THEN
   ALTER TABLE applications DROP CONSTRAINT applications_scope_check,
     ADD CONSTRAINT applications_scope_check CHECK (scope IN ('club','rating','tournament'));
 END IF;
END $$;
CREATE TABLE IF NOT EXISTS media (
 workspace text NOT NULL, scope text NOT NULL, target text NOT NULL,
 version text NOT NULL UNIQUE, content bytea NOT NULL,
 PRIMARY KEY(workspace,scope,target)
);
CREATE TABLE IF NOT EXISTS channels (
 event_id text PRIMARY KEY REFERENCES events(id),
 token text UNIQUE NOT NULL,
 scene text NOT NULL DEFAULT 'off',
 game_id text REFERENCES games(id)
);

-- Existing owners without a primary club are members of their own club.
UPDATE players p SET club_id = (
    SELECT min(c.id) FROM clubs c WHERE c.workspace=p.workspace AND c.deleted_at IS NULL AND c.owner_id=p.id
) WHERE p.club_id IS NULL AND EXISTS (
    SELECT 1 FROM clubs c WHERE c.workspace=p.workspace AND c.deleted_at IS NULL AND c.owner_id=p.id
);

ALTER TABLE accounts ADD COLUMN IF NOT EXISTS blocked boolean NOT NULL DEFAULT false;
DROP INDEX IF EXISTS initial_admin;
ALTER TABLE players ADD COLUMN IF NOT EXISTS merged_into text REFERENCES players(id);
ALTER TABLE events ADD COLUMN IF NOT EXISTS tournament jsonb NOT NULL DEFAULT '{}';
ALTER TABLE events ADD COLUMN IF NOT EXISTS deleted_at timestamptz;
CREATE TABLE IF NOT EXISTS archived_members (
 club_id text REFERENCES clubs(id), player_id text REFERENCES players(id),
 judge boolean NOT NULL, PRIMARY KEY(club_id,player_id)
);
CREATE OR REPLACE VIEW active_clubs AS SELECT * FROM clubs WHERE deleted_at IS NULL;
CREATE OR REPLACE VIEW active_events AS SELECT e.* FROM events e
 WHERE e.deleted_at IS NULL AND EXISTS (SELECT FROM active_clubs c WHERE c.id=e.club_id);
CREATE OR REPLACE VIEW active_games AS SELECT g.* FROM games g
 WHERE g.deleted_at IS NULL AND EXISTS (SELECT FROM active_events e WHERE e.id=g.event_id);

CREATE TABLE IF NOT EXISTS activity_log (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 workspace text NOT NULL, happened timestamptz NOT NULL DEFAULT now(),
 actor text NOT NULL, entity text NOT NULL, target text NOT NULL,
 operation text NOT NULL, previous jsonb, current_value jsonb
);
CREATE INDEX IF NOT EXISTS activity_workspace ON activity_log(workspace,id DESC);

CREATE OR REPLACE FUNCTION log_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 prior jsonb;
 updated jsonb;
 item jsonb;
 space text;
 actor_id text := coalesce(current_setting('mafia.actor',true),'');
 subject text;
BEGIN
 IF TG_OP <> 'INSERT' THEN
   prior := to_jsonb(OLD) - ARRAY['salt','digest','content','token'];
 END IF;
 IF TG_OP <> 'DELETE' THEN
   updated := to_jsonb(NEW) - ARRAY['salt','digest','content','token'];
 END IF;
 item := coalesce(updated,prior);
 space := item->>'workspace';
 subject := coalesce(item->>'id',item->>'target',item->>'player_id');
 IF TG_TABLE_NAME='games' THEN
   space := item->>'club_id';
   prior := (prior - 'state') || jsonb_build_object('outcome',prior#>'{state,outcome}','excluded',prior#>'{state,excluded}','players',prior#>'{state,players}');
   updated := (updated - 'state') || jsonb_build_object('outcome',updated#>'{state,outcome}','excluded',updated#>'{state,excluded}','players',updated#>'{state,players}');
 ELSIF TG_TABLE_NAME='event_staff' THEN
   SELECT workspace INTO space FROM events WHERE id=item->>'event_id';
   subject := item->>'event_id';
 END IF;
 IF prior IS NOT DISTINCT FROM updated THEN RETURN NULL; END IF;
 IF TG_OP='UPDATE' THEN
   SELECT jsonb_object_agg(k,prior->k),jsonb_object_agg(k,updated->k)
     INTO prior,updated FROM jsonb_object_keys(updated) k
     WHERE prior->k IS DISTINCT FROM updated->k;
 END IF;
 INSERT INTO activity_log(workspace,actor,entity,target,operation,previous,current_value)
 VALUES(space,actor_id,TG_TABLE_NAME,subject,TG_OP,prior,updated);
 RETURN NULL;
END $$;
DO $$
DECLARE tab text;
BEGIN
 FOREACH tab IN ARRAY ARRAY['accounts','players','clubs','events','games','event_staff','applications','media'] LOOP
   EXECUTE format('CREATE OR REPLACE TRIGGER activity AFTER INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION log_change()',tab);
 END LOOP;
END $$;
