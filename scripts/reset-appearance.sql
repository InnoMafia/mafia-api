-- Explicit one-time local reset. This script never runs on API startup.
-- Take a backup and stop writes before running with psql -v ON_ERROR_STOP=1.
BEGIN;
LOCK TABLE games, players, clubs, profile_purchases, club_style_purchases IN SHARE ROW EXCLUSIVE MODE;
-- A repeated invocation must fail before touching subsequent purchases.
INSERT INTO shop_reset (singleton) VALUES (true);
INSERT INTO shop_excluded_games (game_id)
SELECT g.id FROM games g
WHERE g.state->>'outcome' IS NOT NULL OR EXISTS (
 SELECT 1 FROM activity_log a WHERE a.entity='games' AND a.workspace=g.club_id
 AND a.target=g.id AND a.current_value->>'outcome' IS NOT NULL
);
DELETE FROM profile_purchases;
DELETE FROM club_style_purchases;
UPDATE players SET appearance=NULL WHERE appearance IS NOT NULL;
UPDATE clubs SET club_style='none' WHERE club_style<>'none';
COMMIT;
