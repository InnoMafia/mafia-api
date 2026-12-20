package repository

import (
	"context"
	"errors"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func directoryError(err error) error {
	var db *pgconn.PgError
	if errors.As(err, &db) {
		switch db.Code {
		case "23505":
			return usecase.ErrAlias
		case "23503":
			return usecase.ErrEntry
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return usecase.ErrEntry
	}
	return err
}
func (d *Database) SaveClub(ctx context.Context, w string, c usecase.Club) error {
	if c.ID == "" {
		tx, err := d.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		owner := usecase.Rights(ctx).ID
		var id string
		err = tx.QueryRow(ctx, "INSERT INTO clubs(workspace,alias,name,city,description,owner_id) VALUES ($1,$2,$3,$4,$5,nullif($6,'')) RETURNING id", w, c.Alias, c.Name, c.City, c.Description, owner).Scan(&id)
		if err != nil {
			return directoryError(err)
		}
		if owner != "" {
			// Ownership always implies membership. Preserve a pre-existing primary club.
			res, err := tx.Exec(ctx, "UPDATE players SET club_id=$1 WHERE workspace=$2 AND id=$3 AND club_id IS NULL", id, w, owner)
			if err != nil {
				return err
			}
			if res.RowsAffected() > 0 {
				if _, err = tx.Exec(ctx, "UPDATE applications SET status='rejected' WHERE workspace=$1 AND scope='club' AND player_id=$2 AND status='pending'", w, owner); err != nil {
					return err
				}
			}
		}
		return tx.Commit(ctx)
	}
	var id string
	return directoryError(d.pool.QueryRow(ctx, "UPDATE clubs SET name=$3,city=$4,description=$5 WHERE workspace=$1 AND alias=$2 AND id=$6 RETURNING id", w, c.Alias, c.Name, c.City, c.Description, c.ID).Scan(&id))
}

func (d *Database) ReadDirectory(ctx context.Context, w string) (usecase.Directory, error) {
	var dir usecase.Directory
	rows, err := d.pool.Query(ctx, "SELECT id,alias,name,city,description,coalesce(owner_id,'') FROM clubs WHERE workspace=$1 ORDER BY name,id", w)
	if err != nil {
		return dir, err
	}
	dir.Clubs, err = pgx.CollectRows(rows, pgx.RowToStructByPos[usecase.Club])
	if err != nil {
		return dir, err
	}
	rows, err = d.pool.Query(ctx, "SELECT id,alias,name,city,coalesce(club_id,'') FROM players WHERE workspace=$1 ORDER BY name,alias", w)
	if err != nil {
		return dir, err
	}
	dir.Players, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.Profile, error) {
		var p usecase.Profile
		err := row.Scan(&p.ID, &p.Alias, &p.Name, &p.City, &p.ClubID)
		return p, err
	})
	if err != nil {
		return dir, err
	}
	rows, err = d.pool.Query(ctx, "SELECT id,club_id,name,kind,method,minimum,rounds,roster FROM events WHERE workspace=$1 ORDER BY created_at DESC", w)
	if err != nil {
		return dir, err
	}
	dir.Events, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.Event, error) {
		var e usecase.Event
		err := row.Scan(&e.ID, &e.ClubID, &e.Name, &e.Kind, &e.Method, &e.Minimum, &e.Rounds, &e.Roster)
		return e, err
	})
	return dir, err
}
