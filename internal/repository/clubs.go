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
		_, err := d.pool.Exec(ctx, "INSERT INTO clubs(workspace,alias,name,city,description) VALUES ($1,$2,$3,$4,$5)", w, c.Alias, c.Name, c.City, c.Description)
		return directoryError(err)
	}
	var id string
	return directoryError(d.pool.QueryRow(ctx, "UPDATE clubs SET name=$3,city=$4,description=$5 WHERE workspace=$1 AND alias=$2 AND id=$6 RETURNING id", w, c.Alias, c.Name, c.City, c.Description, c.ID).Scan(&id))
}

func (d *Database) EnsureWorkspace(ctx context.Context, w string) error {
	if w == "" {
		return nil
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO clubs(id,workspace,alias,name) VALUES($1,$1,
 CASE WHEN $1='local' THEN 'innomafia' ELSE 'club_'||left(md5($1),16) END,
 CASE WHEN $1='local' THEN 'Innopolis Mafia Club' ELSE 'Мой клуб' END) ON CONFLICT(id) DO NOTHING`, w)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO events(workspace,club_id,name,kind,method,is_default) VALUES($1,$1,'Клубные игры','ratings','weighted',true) ON CONFLICT DO NOTHING`, w)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *Database) ReadDirectory(ctx context.Context, w string) (usecase.Directory, error) {
	var dir usecase.Directory
	rows, err := d.pool.Query(ctx, "SELECT id,alias,name,city,description FROM clubs WHERE workspace=$1 ORDER BY name,id", w)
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
