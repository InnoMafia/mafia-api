package repository

import (
	"context"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

func (d *Database) CreateEvent(ctx context.Context, w string, e usecase.Event) (string, error) {
	var id string
	if e.ID != "" {
		err := d.pool.QueryRow(ctx, `UPDATE events SET name=$4,method=$5,ci_enabled=$6
 WHERE workspace=$1 AND club_id=$2 AND kind=$3 AND id=$7 AND NOT rating_closed AND coalesce(tournament->>'Closed','false')<>'true' RETURNING id`, w, e.ClubID, e.Kind, e.Name, e.Method, e.CiEnabled, e.ID).Scan(&id)
		return id, directoryError(err)
	}
	err := d.pool.QueryRow(ctx, "INSERT INTO events(workspace,club_id,name,kind,method,ci_enabled) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id", w, e.ClubID, e.Name, e.Kind, e.Method, e.CiEnabled).Scan(&id)
	return id, directoryError(err)
}
func (d *Database) PublishRound(ctx context.Context, w, id string, round int, ids []string, tables []judge.State) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	res, err := tx.Exec(ctx, "UPDATE events SET rounds=$3,roster=$4 WHERE workspace=$1 AND id=$2 AND kind='tournaments' AND tournament='{}' AND rounds=$3::integer-1", w, id, round, ids)
	if err != nil {
		return err
	}
	if res.RowsAffected() != 1 {
		return usecase.ErrRound
	}
	for _, table := range tables {
		if _, err := insertGame(ctx, tx, w, table); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Take the same event lock as CreateGame before checking unfinished games.
func (d *Database) SetRatingClosed(ctx context.Context, w, id string, closed bool) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var current bool
	if err = tx.QueryRow(ctx, "SELECT rating_closed FROM active_events WHERE workspace=$1 AND id=$2 AND kind='ratings' FOR UPDATE", w, id).Scan(&current); err != nil {
		return directoryError(err)
	}
	if current == closed {
		return nil
	}
	if closed {
		var unfinished bool
		err = tx.QueryRow(ctx, `SELECT bool_or(state->>'outcome' IS NULL) IS TRUE FROM
 (SELECT state FROM games WHERE club_id=$1 AND event_id=$2 AND deleted_at IS NULL ORDER BY id FOR UPDATE) games`, w, id).Scan(&unfinished)
		if err != nil {
			return err
		}
		if unfinished {
			return usecase.ErrUnfinished
		}
	}
	if _, err = tx.Exec(ctx, "UPDATE events SET rating_closed=$3 WHERE workspace=$1 AND id=$2", w, id, closed); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
