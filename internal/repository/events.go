package repository

import (
	"context"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

func (d *Database) CreateEvent(ctx context.Context, w string, e usecase.Event) (string, error) {
	var id string
	if e.ID != "" {
		err := d.pool.QueryRow(ctx, `UPDATE events SET name=$4,method=$5,minimum=$6
 WHERE workspace=$1 AND club_id=$2 AND kind=$3 AND id=$7 RETURNING id`, w, e.ClubID, e.Kind, e.Name, e.Method, e.Minimum, e.ID).Scan(&id)
		return id, directoryError(err)
	}
	err := d.pool.QueryRow(ctx, "INSERT INTO events(workspace,club_id,name,kind,method,minimum) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id", w, e.ClubID, e.Name, e.Kind, e.Method, e.Minimum).Scan(&id)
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
