package repository

import (
	"context"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const adminOverview = `SELECT jsonb_build_object(
 'users',coalesce((SELECT jsonb_agg(jsonb_build_object('id',player_id,'email',email,'admin',admin,'blocked',blocked)) FROM accounts a JOIN players p ON p.id=a.player_id WHERE a.workspace=$1 AND p.merged_into IS NULL),'[]'),
 'trash',coalesce((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.removed DESC) FROM (
 SELECT id, 'club' AS kind,name,deleted_at AS removed FROM clubs WHERE workspace=$1 AND deleted_at IS NOT NULL
 UNION ALL SELECT id,kind,name,deleted_at FROM events WHERE workspace=$1 AND deleted_at IS NOT NULL AND club_id IN(SELECT id FROM active_clubs)
 UNION ALL SELECT g.id,'game',e.name||' · Игра '||g.number,g.deleted_at FROM games g JOIN active_events e ON g.event_id=e.id WHERE g.club_id=$1 AND g.deleted_at IS NOT NULL
 ) t),'[]'))`

const activityPage = `SELECT jsonb_build_object('log',coalesce(jsonb_agg(to_jsonb(t) ORDER BY id DESC),'[]')) FROM (
 SELECT l.id,l.happened,l.actor,coalesce(p.alias,'') AS alias,l.entity,l.target,l.operation,l.previous,l.current_value
 FROM activity_log l LEFT JOIN players p ON p.id=l.actor WHERE l.workspace=$1 AND ($2::bigint=0 OR l.id<$2)
 ORDER BY l.id DESC LIMIT 50) t`

func (d *Database) Admin(ctx context.Context, w string, c usecase.AdminCommand) (map[string]any, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	result := map[string]any{}
	if c.Action != "list" && c.Action != "log" {
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", w); err != nil {
			return nil, err
		}
	}
	var admin bool
	err = tx.QueryRow(ctx, "SELECT admin AND NOT blocked FROM accounts WHERE workspace=$1 AND player_id=$2 FOR SHARE", w, usecase.Rights(ctx).ID).Scan(&admin)
	if err != nil || !admin {
		return nil, usecase.ErrGameForbidden
	}
	switch c.Action {
	case "list":
		err = tx.QueryRow(ctx, adminOverview, w).Scan(&result)
	case "log":
		err = tx.QueryRow(ctx, activityPage, w, c.Before).Scan(&result)
	case "merge":
		err = mergeProfiles(ctx, tx, w, c.Target, c.Value)
	case "restoreClub":
		err = restoreClub(ctx, tx, w, c.Target)
	case "transfer":
		err = transferClub(ctx, tx, w, c.Target, c.Value)
	default:
		err = adminUpdate(ctx, tx, w, c)
	}
	if err != nil {
		return nil, directoryError(err)
	}
	return result, tx.Commit(ctx)
}

func changed(tag pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return usecase.ErrAdminConflict
	}
	return nil
}

func adminUpdate(ctx context.Context, tx pgx.Tx, w string, c usecase.AdminCommand) error {
	const account = " WHERE workspace=$1 AND player_id=$2 AND player_id IN(SELECT id FROM players WHERE merged_into IS NULL)"
	const game = " WHERE club_id=$1 AND id=$2 AND revision=$3 AND deleted_at IS NULL AND event_id IN(SELECT id FROM active_events)"
	switch c.Action {
	case "block", "unblock":
		if err := changed(tx.Exec(ctx, "UPDATE accounts SET blocked=$3"+account, w, c.Target, c.Action == "block")); err != nil {
			return err
		}
		if c.Action == "block" {
			_, err := tx.Exec(ctx, "DELETE FROM sessions WHERE player_id=$1", c.Target)
			return err
		}
		return nil
	case "promote", "demote":
		return changed(tx.Exec(ctx, "UPDATE accounts SET admin=$3"+account+" AND NOT blocked", w, c.Target, c.Action == "promote"))
	case "email":
		return changed(tx.Exec(ctx, "UPDATE accounts SET email=$3"+account, w, c.Target, c.Value))
	case "restoreEvent":
		return changed(tx.Exec(ctx, "UPDATE events SET deleted_at=NULL WHERE workspace=$1 AND id=$2 AND deleted_at IS NOT NULL AND club_id IN(SELECT id FROM active_clubs)", w, c.Target))
	case "restoreGame":
		return changed(tx.Exec(ctx, "UPDATE games SET deleted_at=NULL,revision=revision+1 WHERE club_id=$1 AND id=$2 AND deleted_at IS NOT NULL AND event_id IN(SELECT id FROM active_events)", w, c.Target))
	case "trashGame":
		return changed(tx.Exec(ctx, "UPDATE games SET deleted_at=now(),revision=revision+1"+game, w, c.Target, c.Revision))
	case "exclude", "include":
		return changed(tx.Exec(ctx, "UPDATE games SET state=jsonb_set(state,'{excluded}',to_jsonb($4::boolean)),revision=revision+1"+game, w, c.Target, c.Revision, c.Action == "exclude"))
	case "result":
		return changed(tx.Exec(ctx, "UPDATE games SET state=jsonb_set(state,'{outcome}',coalesce(to_jsonb(nullif($4::text,'')),'null'::jsonb)),revision=revision+1"+game, w, c.Target, c.Revision, c.Value))
	}
	return usecase.ErrEntry
}

func transferClub(ctx context.Context, tx pgx.Tx, w, id, player string) error {
	if err := changed(tx.Exec(ctx, `UPDATE clubs SET owner_id=$3 WHERE workspace=$1 AND id=$2 AND deleted_at IS NULL
 AND EXISTS(SELECT FROM accounts WHERE workspace=$1 AND player_id=$3 AND NOT blocked)`, w, id, player)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "UPDATE players SET club_id=$2 WHERE workspace=$1 AND id=$3 AND club_id IS NULL", w, id, player)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "DELETE FROM applications WHERE workspace=$1 AND scope='club' AND player_id=$2 AND status='pending'", w, player)
	return err
}

func restoreClub(ctx context.Context, tx pgx.Tx, w, id string) error {
	if err := changed(tx.Exec(ctx, "UPDATE clubs SET deleted_at=NULL WHERE workspace=$1 AND id=$2 AND deleted_at IS NOT NULL", w, id)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE players p SET club_id=m.club_id,club_judge=m.judge FROM archived_members m
 WHERE m.club_id=$1 AND p.id=m.player_id AND p.club_id IS NULL AND p.merged_into IS NULL`, id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "DELETE FROM archived_members WHERE club_id=$1", id)
	return err
}
