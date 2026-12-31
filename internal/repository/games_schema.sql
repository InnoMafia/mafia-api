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
    alias text NOT NULL,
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
ALTER TABLE players ADD COLUMN IF NOT EXISTS appearance jsonb;

-- Written only by the explicit shop reset, never by startup migrations.
CREATE TABLE IF NOT EXISTS shop_catalog (
 workspace text NOT NULL, id text NOT NULL,
 title text NOT NULL, price integer NOT NULL CHECK (price BETWEEN 1 AND 1000000),
 hidden boolean NOT NULL, color text NOT NULL, revision integer NOT NULL,
 PRIMARY KEY(workspace,id)
);
ALTER TABLE shop_catalog ADD COLUMN IF NOT EXISTS deleted boolean NOT NULL DEFAULT false;
ALTER TABLE shop_catalog ADD COLUMN IF NOT EXISTS frame_style text NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS wallet_adjustments (
 workspace text NOT NULL, id text NOT NULL, kind text NOT NULL CHECK (kind IN ('player','club')),
 target text NOT NULL, amount integer NOT NULL CHECK (amount<>0 AND abs(amount)<=1000000),
 actor text NOT NULL REFERENCES players(id), reason text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(workspace,id)
);
CREATE INDEX IF NOT EXISTS adjustments_by_wallet ON wallet_adjustments(workspace,kind,target,created_at DESC);
CREATE TABLE IF NOT EXISTS shop_reset (
 singleton boolean PRIMARY KEY CHECK (singleton),
 started_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS shop_excluded_games (
 game_id text PRIMARY KEY
);

CREATE TABLE IF NOT EXISTS profile_purchases (
    player_id text NOT NULL REFERENCES players(id),
    category text NOT NULL,
    item text NOT NULL,
    price integer NOT NULL CHECK (price > 0),
    purchased_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (player_id, category, item)
);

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
ALTER TABLE clubs ADD COLUMN IF NOT EXISTS elo_verified boolean NOT NULL DEFAULT false;
ALTER TABLE clubs ADD COLUMN IF NOT EXISTS address text NOT NULL DEFAULT '';
ALTER TABLE clubs ADD COLUMN IF NOT EXISTS telegram text NOT NULL DEFAULT '';
ALTER TABLE clubs ADD COLUMN IF NOT EXISTS vk text NOT NULL DEFAULT '';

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
CREATE TABLE IF NOT EXISTS sessions (
 digest bytea PRIMARY KEY,
 player_id text NOT NULL REFERENCES accounts(player_id),
 expires_at timestamptz NOT NULL
);
ALTER TABLE clubs ADD COLUMN IF NOT EXISTS deleted_at timestamptz;
-- Keep the old alias in the trash but reserve addresses only for active clubs.
CREATE UNIQUE INDEX IF NOT EXISTS clubs_active_alias ON clubs(alias) WHERE deleted_at IS NULL;
ALTER TABLE clubs DROP CONSTRAINT IF EXISTS clubs_alias_key;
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
-- Only first-admin registration is exclusive (see Register's workspace lock).
-- Promoted admins can coexist, including when reapplying this schema.
DROP INDEX IF EXISTS initial_admin;
ALTER TABLE players ADD COLUMN IF NOT EXISTS merged_into text REFERENCES players(id);
ALTER TABLE events ADD COLUMN IF NOT EXISTS tournament jsonb NOT NULL DEFAULT '{}';
ALTER TABLE events ADD COLUMN IF NOT EXISTS rating_closed boolean NOT NULL DEFAULT false;
ALTER TABLE events ADD COLUMN IF NOT EXISTS deleted_at timestamptz;
ALTER TABLE events ADD COLUMN IF NOT EXISTS ci_enabled boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS archived_members (
 club_id text REFERENCES clubs(id), player_id text REFERENCES players(id),
 judge boolean NOT NULL, PRIMARY KEY(club_id,player_id)
);
ALTER TABLE clubs ADD COLUMN IF NOT EXISTS club_style text NOT NULL DEFAULT 'none';
CREATE TABLE IF NOT EXISTS club_style_purchases (
 workspace text NOT NULL,
 club_id text NOT NULL,
 style text NOT NULL,
 price integer NOT NULL CHECK (price > 0),
 purchased_at timestamptz NOT NULL DEFAULT now(),
 purchased_by text NOT NULL,
 PRIMARY KEY (club_id,style),
 FOREIGN KEY (workspace,club_id) REFERENCES clubs(workspace,id)
);
CREATE OR REPLACE VIEW active_clubs AS SELECT * FROM clubs WHERE deleted_at IS NULL;
CREATE OR REPLACE VIEW active_events AS SELECT e.* FROM events e
 WHERE e.deleted_at IS NULL AND EXISTS (SELECT FROM active_clubs c WHERE c.id=e.club_id);
CREATE OR REPLACE VIEW active_games AS SELECT g.* FROM games g
 WHERE g.deleted_at IS NULL AND EXISTS (SELECT FROM active_events e WHERE e.id=g.event_id);

CREATE TABLE IF NOT EXISTS site_news (
 id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
 workspace text NOT NULL,
 title text NOT NULL,
 content text NOT NULL,
 category text NOT NULL,
 published_at timestamptz,
 updated_at timestamptz NOT NULL DEFAULT now(),
 revision integer NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS news_feed_order ON site_news(workspace,published_at DESC,id DESC) WHERE published_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS news_management ON site_news(workspace,updated_at DESC,id DESC);

CREATE TABLE IF NOT EXISTS activity_log (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 workspace text NOT NULL, happened timestamptz NOT NULL DEFAULT now(),
 actor text NOT NULL, entity text NOT NULL, target text NOT NULL,
 operation text NOT NULL, previous jsonb, current_value jsonb
);
CREATE INDEX IF NOT EXISTS activity_game_results ON activity_log(workspace,target,id)
 WHERE entity='games' AND current_value->>'outcome' IS NOT NULL;
CREATE INDEX IF NOT EXISTS activity_memberships ON activity_log(workspace,target,id)
 WHERE entity='players' AND current_value ? 'club_id';
CREATE INDEX IF NOT EXISTS activity_workspace ON activity_log(workspace,id DESC);

CREATE TABLE IF NOT EXISTS delegations (
 workspace text NOT NULL,
 scope text NOT NULL CHECK(scope IN ('club','rating','tournament','site')),
 target text NOT NULL,
 player_id text NOT NULL REFERENCES accounts(player_id),
 label text NOT NULL,
 permissions text[] NOT NULL,
 expires_at timestamptz,
 until_finish boolean NOT NULL DEFAULT false,
 PRIMARY KEY (workspace,scope,target,player_id)
);
CREATE INDEX IF NOT EXISTS delegations_by_player ON delegations(workspace,player_id);
-- OBS links are shared per event. Once any operator loses access, the
-- remaining operators must get a fresh link. Legacy links predate all grants.
ALTER TABLE channels ADD COLUMN IF NOT EXISTS issued_at timestamptz NOT NULL DEFAULT '-infinity';
ALTER TABLE channels ALTER COLUMN issued_at SET DEFAULT now();

-- Channel zero preserves existing OBS URLs. Other channels follow a physical table.
ALTER TABLE channels ADD COLUMN IF NOT EXISTS slot integer NOT NULL DEFAULT 0;
ALTER TABLE channels ADD COLUMN IF NOT EXISTS settings jsonb NOT NULL DEFAULT '{}';
DO $$ BEGIN
 IF EXISTS (SELECT FROM pg_constraint WHERE conrelid='channels'::regclass
   AND contype='p' AND cardinality(conkey)=1) THEN
   ALTER TABLE channels DROP CONSTRAINT channels_pkey, ADD PRIMARY KEY(event_id,slot);
 END IF;
END $$;
CREATE TABLE IF NOT EXISTS speech_clocks (
 game_id text PRIMARY KEY REFERENCES games(id) ON DELETE CASCADE,
 speaker integer NOT NULL, remaining_ms integer NOT NULL, running boolean NOT NULL,
 changed_at timestamptz NOT NULL DEFAULT now()
);

CREATE OR REPLACE VIEW valid_channels AS
 SELECT ch.* FROM channels ch JOIN events e ON e.id=ch.event_id
 WHERE e.kind='tournaments' AND NOT EXISTS (
   SELECT FROM delegations d
   WHERE d.workspace=e.workspace AND 'broadcast'=ANY(d.permissions)
     AND d.expires_at > ch.issued_at AND d.expires_at <= now()
     AND ((d.scope='club' AND d.target=e.club_id)
       OR (d.scope='tournament' AND d.target=e.id))
 );

CREATE OR REPLACE FUNCTION release_broadcast() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='event_staff' THEN
   IF OLD.role='operator' THEN DELETE FROM channels WHERE event_id=OLD.event_id; END IF;
 ELSIF 'broadcast'=ANY(OLD.permissions) THEN
   IF TG_OP='UPDATE' AND 'broadcast'=ANY(NEW.permissions)
      AND (OLD.expires_at IS NULL OR OLD.expires_at>now()) THEN
     RETURN NULL;
   END IF;
   DELETE FROM channels ch USING events e
    WHERE e.id=ch.event_id AND e.workspace=OLD.workspace
      AND (OLD.expires_at IS NULL OR OLD.expires_at>ch.issued_at)
      AND ((OLD.scope='club' AND e.club_id=OLD.target)
        OR (OLD.scope='tournament' AND e.id=OLD.target));
 END IF;
 RETURN NULL;
END $$;
CREATE OR REPLACE TRIGGER revoke_broadcast AFTER UPDATE OR DELETE ON delegations
 FOR EACH ROW EXECUTE FUNCTION release_broadcast();
CREATE OR REPLACE TRIGGER revoke_operator AFTER DELETE ON event_staff
 FOR EACH ROW EXECUTE FUNCTION release_broadcast();

CREATE TABLE IF NOT EXISTS role_templates (
 workspace text NOT NULL,
 scope text NOT NULL,
 target text NOT NULL,
 label text NOT NULL,
 permissions text[] NOT NULL,
 PRIMARY KEY(workspace,scope,target,label)
);
-- Leaving a club, including via administrative edits, ends its delegated access.
CREATE OR REPLACE FUNCTION release_club_grants() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.club_id IS DISTINCT FROM NEW.club_id THEN
  DELETE FROM delegations WHERE workspace=OLD.workspace AND scope='club'
   AND target=OLD.club_id AND player_id=OLD.id;
 END IF;
 RETURN NULL;
END $$;
CREATE OR REPLACE TRIGGER release_grants AFTER UPDATE OF club_id ON players
 FOR EACH ROW EXECUTE FUNCTION release_club_grants();

-- Expiration on completion is final, even if an event is reopened.
CREATE OR REPLACE FUNCTION finish_grants() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.rating_closed OR NEW.tournament->>'Closed'='true' THEN
  DELETE FROM delegations WHERE workspace=NEW.workspace AND target=NEW.id AND until_finish;
 END IF;
 RETURN NULL;
END $$;
CREATE OR REPLACE TRIGGER end_grants AFTER UPDATE OF tournament,rating_closed ON events
 FOR EACH ROW EXECUTE FUNCTION finish_grants();

ALTER TABLE games ADD COLUMN IF NOT EXISTS judge_id text;
ALTER TABLE games ADD COLUMN IF NOT EXISTS event_name text;
ALTER TABLE games ADD COLUMN IF NOT EXISTS club_name text;
ALTER TABLE games ADD COLUMN IF NOT EXISTS annul_reason text;
ALTER TABLE activity_log ADD COLUMN IF NOT EXISTS club_ref text;
CREATE INDEX IF NOT EXISTS activity_club ON activity_log(workspace,club_ref,id DESC);
-- Freeze labels on first result. For historical games use the available names.
UPDATE games g SET event_name=e.name,club_name=c.name FROM events e JOIN clubs c ON c.id=e.club_id
 WHERE e.id=g.event_id AND g.event_name IS NULL AND g.state->>'outcome' IS NOT NULL;
CREATE OR REPLACE FUNCTION capture_game_labels() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.event_name IS NULL AND NEW.state->>'outcome' IS NOT NULL THEN
  SELECT e.name,c.name INTO NEW.event_name,NEW.club_name FROM events e JOIN clubs c ON c.id=e.club_id WHERE e.id=NEW.event_id;
 END IF;
 RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER capture_history BEFORE INSERT OR UPDATE OF state ON games
 FOR EACH ROW EXECUTE FUNCTION capture_game_labels();

CREATE OR REPLACE FUNCTION log_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 prior jsonb;
 updated jsonb;
 item jsonb;
 space text;
 owning_club text;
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
 IF TG_TABLE_NAME='clubs' THEN owning_club:=subject;
 ELSIF TG_TABLE_NAME='players' THEN owning_club:=coalesce(updated->>'club_id',prior->>'club_id');
 ELSIF TG_TABLE_NAME='events' THEN owning_club:=item->>'club_id';
 ELSIF TG_TABLE_NAME IN ('games','event_staff') THEN SELECT club_id INTO owning_club FROM events WHERE id=item->>'event_id';
 ELSIF item->>'scope'='club' THEN owning_club:=item->>'target';
 ELSIF item->>'scope' IN ('rating','tournament') THEN SELECT club_id INTO owning_club FROM events WHERE id=item->>'target';
 END IF;
 IF prior IS NOT DISTINCT FROM updated THEN RETURN NULL; END IF;
 IF TG_OP='UPDATE' THEN
   SELECT jsonb_object_agg(k,prior->k),jsonb_object_agg(k,updated->k)
     INTO prior,updated FROM jsonb_object_keys(updated) k
     WHERE prior->k IS DISTINCT FROM updated->k;
   IF TG_TABLE_NAME IN ('applications','delegations') THEN
     updated := updated || jsonb_build_object('player_id',item->>'player_id');
   END IF;
 END IF;
 INSERT INTO activity_log(workspace,actor,entity,target,operation,previous,current_value,club_ref)
 VALUES(space,actor_id,TG_TABLE_NAME,subject,TG_OP,prior,updated,owning_club);
 RETURN NULL;
END $$;
DO $$
DECLARE tab text;
BEGIN
 FOREACH tab IN ARRAY ARRAY['accounts','players','clubs','events','games','event_staff','applications','media','delegations','role_templates','site_news','shop_catalog'] LOOP
   EXECUTE format('CREATE OR REPLACE TRIGGER activity AFTER INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION log_change()',tab);
 END LOOP;
END $$;
