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
	err = tx.QueryRow(ctx, `SELECT id FROM clubs WHERE workspace=$1 AND (owner_id=$2 OR $3)
 AND (($4='club' AND id=$5) OR ($4='event' AND id=(SELECT club_id FROM events WHERE workspace=$1 AND id=$5))) FOR UPDATE`, w, actor.ID, actor.Admin, scope, id).Scan(&club)
	if err == pgx.ErrNoRows {
		return usecase.ErrGameForbidden
	}
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, "SELECT id FROM events WHERE workspace=$1 AND club_id=$2 AND ($3='club' OR id=$4) ORDER BY id FOR UPDATE", w, club, scope, id)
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
	if len(ids) > 0 {
		for _, query := range []string{
			"DELETE FROM channels WHERE event_id=ANY($1)",
			"DELETE FROM event_staff WHERE event_id=ANY($1)",
			"DELETE FROM games WHERE event_id=ANY($1)",
			"DELETE FROM applications WHERE scope='tournament' AND target=ANY($1)",
			"DELETE FROM media WHERE scope IN ('rating','tournament') AND target=ANY($1)",
			"DELETE FROM events WHERE id=ANY($1)",
		} {
			if _, err = tx.Exec(ctx, query, ids); err != nil {
				return err
			}
		}
	}
	if scope == "club" {
		for _, query := range []string{
			"DELETE FROM applications WHERE workspace=$1 AND scope='club' AND target=$2",
			"DELETE FROM media WHERE workspace=$1 AND scope='club' AND target=$2",
			"UPDATE players SET club_id=NULL,club_judge=false WHERE workspace=$1 AND club_id=$2",
			"DELETE FROM clubs WHERE workspace=$1 AND id=$2",
		} {
			if _, err = tx.Exec(ctx, query, w, club); err != nil {
				return err
			}
		}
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
	err = tx.QueryRow(ctx, "SELECT coalesce(owner_id,'') FROM clubs WHERE workspace=$1 AND id=$2 FOR UPDATE", w, club).Scan(&owner)
	if err != nil {
		return directoryError(err)
	}
	if owner == player {
		if successor == "" || successor == player {
			return usecase.ErrEntry
		}
		res, err := tx.Exec(ctx, `UPDATE clubs SET owner_id=$3 WHERE workspace=$1 AND id=$2 AND EXISTS(
   SELECT 1 FROM players p JOIN accounts a ON p.id=a.player_id WHERE p.workspace=$1 AND p.club_id=$2 AND p.id=$3 FOR UPDATE OF p)`, w, club, successor)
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
