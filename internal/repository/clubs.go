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
	var available bool
	err := d.pool.QueryRow(ctx, `WITH target AS (
 SELECT id, ($7::boolean OR alias=$2 OR alias_available_at IS NULL OR alias_available_at<=now()) AS allowed
 FROM active_clubs WHERE workspace=$1 AND id=$6 FOR UPDATE
 ), saved AS (
 UPDATE clubs AS item SET alias=$2,name=$3,city=$4,description=$5,
 alias_available_at=CASE WHEN alias=$2 OR $7 THEN alias_available_at ELSE now()+interval '1 month' END
 FROM target WHERE item.id=target.id AND target.allowed RETURNING item.id
 )
 SELECT allowed FROM target`, w, c.Alias, c.Name, c.City, c.Description, c.ID, c.AdminOverride).Scan(&available)
	if err != nil {
		return directoryError(err)
	}
	if !available {
		return usecase.ErrAliasCooldown
	}
	return nil
}

func (d *Database) ReadDirectory(ctx context.Context, w string) (usecase.Directory, error) {
	var dir usecase.Directory
	rows, err := d.pool.Query(ctx, "SELECT id,alias,name,city,description,coalesce(owner_id,'') FROM active_clubs WHERE workspace=$1 ORDER BY name,id", w)
	if err != nil {
		return dir, err
	}
	dir.Clubs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.Club, error) {
		var c usecase.Club
		err := row.Scan(&c.ID, &c.Alias, &c.Name, &c.City, &c.Description, &c.OwnerID)
		return c, err
	})
	if err != nil {
		return dir, err
	}
	rows, err = d.pool.Query(ctx, "SELECT id,alias,name,city,coalesce(club_id,'') FROM players WHERE workspace=$1 AND merged_into IS NULL ORDER BY name,alias", w)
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
	rows, err = d.pool.Query(ctx, "SELECT id,club_id,name,kind,method,minimum,rounds,roster,tournament FROM active_events WHERE workspace=$1 ORDER BY created_at DESC", w)
	if err != nil {
		return dir, err
	}
	dir.Events, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.Event, error) {
		var e usecase.Event
		err := row.Scan(&e.ID, &e.ClubID, &e.Name, &e.Kind, &e.Method, &e.Minimum, &e.Rounds, &e.Roster, &e.Tournament)
		return e, err
	})
	return dir, err
}
