package repository

import (
	"context"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
)

// A merged profile stays as a tombstone so its credentials cannot be reused.
func mergeProfiles(ctx context.Context, tx pgx.Tx, w, src, dst string) error {
	if src == dst || dst == "" {
		return usecase.ErrEntry
	}
	if _, err := tx.Exec(ctx, "LOCK TABLE players,accounts,clubs,events,games,applications,event_staff IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	var valid, conflict bool
	err := tx.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM players WHERE workspace=$1 AND id IN ($2,$3) AND merged_into IS NULL)=2
 AND NOT EXISTS(SELECT FROM accounts WHERE player_id=$2 AND admin)
 AND (NOT EXISTS(SELECT FROM accounts WHERE player_id=$2) OR EXISTS(SELECT FROM accounts WHERE player_id=$3 AND NOT blocked)),
 EXISTS(SELECT FROM events WHERE workspace=$1 AND (roster @> ARRAY[$2,$3]::text[] OR
 (tournament->'Members' @> jsonb_build_array(jsonb_build_object('ID',$2::text),jsonb_build_object('ID',$3::text))) OR
 (tournament->'Judges' ? $2 AND tournament->'Judges' ? $3)))
 OR EXISTS(SELECT FROM games WHERE club_id=$1 AND state->'players' @> jsonb_build_array(jsonb_build_object('profileId',$2::text),jsonb_build_object('profileId',$3::text)))`, w, src, dst).Scan(&valid, &conflict)
	if err != nil {
		return err
	}
	if !valid {
		return usecase.ErrAdminConflict
	}
	var losesClub bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM active_clubs c JOIN players p ON p.id=$3
      WHERE c.workspace=$1 AND c.owner_id=$2 AND p.club_id IS NOT NULL AND p.club_id<>c.id)`, w, src, dst).Scan(&losesClub)
	if err != nil {
		return err
	}
	if losesClub {
		return usecase.ErrClubOwner
	}
	if conflict {
		return usecase.ErrMergeConflict
	}
	for _, sql := range []string{
		`UPDATE games SET state=jsonb_set(state,'{players}',(SELECT jsonb_agg(CASE WHEN seat->>'profileId'=$1
 THEN seat||jsonb_build_object('profileId',$2::text,'alias',(SELECT alias FROM players WHERE id=$2)) ELSE seat END ORDER BY n)
 FROM jsonb_array_elements(state->'players') WITH ORDINALITY AS seats(seat,n))),revision=revision+1
 WHERE club_id=(SELECT workspace FROM players WHERE id=$1) AND state->'players' @> jsonb_build_array(jsonb_build_object('profileId',$1::text))`,
		`UPDATE events SET tournament=replace(tournament::text,to_jsonb($1::text)::text,to_jsonb($2::text)::text)::jsonb
 WHERE workspace=(SELECT workspace FROM players WHERE id=$1) AND position(to_jsonb($1::text)::text in tournament::text)>0`,
		"UPDATE events SET roster=array_replace(roster,$1,$2) WHERE $1=ANY(roster) AND workspace=(SELECT workspace FROM players WHERE id=$1)",
		"UPDATE wallet_adjustments SET target=$2 WHERE kind='player' AND target=$1",
		"UPDATE clubs SET owner_id=$2 WHERE owner_id=$1",
		`INSERT INTO profile_purchases(player_id,category,item,price,purchased_at)
 SELECT $2,category,item,price,purchased_at FROM profile_purchases WHERE player_id=$1
 ON CONFLICT DO NOTHING`,
		"INSERT INTO event_staff SELECT event_id,$2,role FROM event_staff WHERE player_id=$1 ON CONFLICT DO NOTHING",

		`INSERT INTO applications SELECT workspace,scope,target,$2,status FROM applications WHERE player_id=$1
 ON CONFLICT(workspace,scope,target,player_id) DO UPDATE SET status='accepted' WHERE excluded.status='accepted'`,

		"INSERT INTO archived_members SELECT club_id,$2,judge FROM archived_members WHERE player_id=$1 ON CONFLICT DO NOTHING",

		"UPDATE media SET target=$2 WHERE scope='player' AND target=$1 AND NOT EXISTS(SELECT FROM media WHERE scope='player' AND target=$2)",
		`UPDATE players p SET club_id=coalesce(p.club_id,s.club_id),club_judge=p.club_judge OR (s.club_judge AND (p.club_id IS NULL OR p.club_id=s.club_id)) FROM players s WHERE p.id=$2 AND s.id=$1`,
		"UPDATE players SET merged_into=$2,club_id=NULL,club_judge=false WHERE id=$1",
	} {
		if _, err = tx.Exec(ctx, sql, src, dst); err != nil {
			return err
		}
	}
	for _, sql := range []string{
		"DELETE FROM event_staff WHERE player_id=$1",
		"DELETE FROM applications WHERE player_id=$1",
		"DELETE FROM archived_members WHERE player_id=$1",
		"DELETE FROM profile_purchases WHERE player_id=$1",
		"UPDATE accounts SET blocked=true WHERE player_id=$1",
		"DELETE FROM sessions WHERE player_id=$1",
	} {
		if _, err = tx.Exec(ctx, sql, src); err != nil {
			return err
		}
	}
	return nil
}
