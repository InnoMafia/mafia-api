package repository

import (
	"context"

	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
)

// Lock the owning club before its events. A concurrent transfer cannot authorize a stale owner.
func (d *Database) DeleteEntry(ctx context.Context, w, scope, id string, actor usecase.Identity) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var club string
	err = tx.QueryRow(ctx, `SELECT id FROM active_clubs WHERE workspace=$1 AND (owner_id=$2 OR $3 OR ($4='event' AND ($6 OR EXISTS(SELECT FROM event_staff WHERE event_id=$5 AND player_id=$2 AND role='organizer'))))
 AND (($4='club' AND id=$5) OR ($4='event' AND id=(SELECT club_id FROM active_events WHERE workspace=$1 AND id=$5))) FOR UPDATE`, w, actor.ID, actor.Admin, scope, id, usecase.Rights(ctx).Has(id, "delete")).Scan(&club)
	if err == pgx.ErrNoRows {
		return usecase.ErrGameForbidden
	}
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, "SELECT id FROM active_events WHERE workspace=$1 AND club_id=$2 AND ($3='club' OR id=$4) ORDER BY id FOR UPDATE", w, club, scope, id)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if scope == "event" && len(ids) == 0 {
		return usecase.ErrEntry
	}
	if _, err = tx.Exec(ctx, "DELETE FROM channels WHERE event_id=ANY($1)", ids); err != nil {
		return err
	}
	if scope == "event" {
		_, err = tx.Exec(ctx, "UPDATE events SET deleted_at=now() WHERE id=$1", id)
	} else {
		if _, err = tx.Exec(ctx, "INSERT INTO archived_members SELECT club_id,id,club_judge FROM players WHERE club_id=$1 FOR UPDATE", club); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE players SET club_id=NULL,club_judge=false WHERE club_id=$1", club); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE clubs SET deleted_at=now() WHERE id=$1", club)
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *Database) LeaveClub(ctx context.Context, w, club, player, successor string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var owner string
	err = tx.QueryRow(ctx, "SELECT coalesce(owner_id,'') FROM active_clubs WHERE workspace=$1 AND id=$2 FOR UPDATE", w, club).Scan(&owner)
	if err != nil {
		return directoryError(err)
	}
	if owner == player {
		if successor == "" || successor == player {
			return usecase.ErrEntry
		}
		res, err := tx.Exec(ctx, `UPDATE clubs SET owner_id=$3 WHERE workspace=$1 AND id=$2 AND EXISTS(
   SELECT 1 FROM players p JOIN accounts a ON p.id=a.player_id WHERE p.workspace=$1 AND p.club_id=$2 AND p.id=$3 AND a.workspace=$1 AND NOT a.blocked AND p.merged_into IS NULL FOR UPDATE OF p,a)`, w, club, successor)
		if err != nil {
			return err
		}
		if res.RowsAffected() != 1 {
			return usecase.ErrEntry
		}
	} else if successor != "" {
		return usecase.ErrGameForbidden
	}
	res, err := tx.Exec(ctx, "UPDATE players SET club_id=NULL,club_judge=false WHERE workspace=$1 AND id=$2 AND club_id=$3", w, player, club)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 && player != owner {
		return usecase.ErrGameForbidden
	}
	_, err = tx.Exec(ctx, "DELETE FROM applications WHERE workspace=$1 AND scope='club' AND player_id=$2 AND target=$3", w, player, club)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
