package repository

import (
	"context"
	"errors"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
)

func (d *Database) Register(ctx context.Context, w, email, alias, name string, salt, hash []byte, admin bool) (string, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, "INSERT INTO players(workspace,alias,name) VALUES($1,$2,$3) RETURNING id", w, alias, name).Scan(&id)
	if err != nil {
		return "", directoryError(err)
	}
	_, err = tx.Exec(ctx, "INSERT INTO accounts(player_id,workspace,salt,digest,admin,email) VALUES($1,$2,$3,$4,$5,$6)", id, w, salt, hash, admin, email)
	if err != nil {
		return "", directoryError(err)
	}
	return id, tx.Commit(ctx)
}
func (d *Database) Password(ctx context.Context, w, email string) (string, []byte, []byte, error) {
	var id string
	var salt, hash []byte
	err := d.pool.QueryRow(ctx, `SELECT a.player_id,a.salt,a.digest FROM accounts a JOIN players p ON p.id=a.player_id WHERE a.workspace=$1 AND a.email=$2`, w, email).Scan(&id, &salt, &hash)
	return id, salt, hash, err
}
func (d *Database) Login(ctx context.Context, id string, token, old []byte) error {
	_, err := d.pool.Exec(ctx, `WITH expired AS (DELETE FROM sessions WHERE expires_at<now() OR digest=$3)
 INSERT INTO sessions(player_id,digest,expires_at) VALUES($1,$2,now()+interval '7 days')`, id, token, old)
	return err
}
func (d *Database) Logout(ctx context.Context, token []byte) error {
	_, err := d.pool.Exec(ctx, "DELETE FROM sessions WHERE digest=$1", token)
	return err
}
func (d *Database) Identify(ctx context.Context, w string, token []byte) (usecase.Identity, error) {
	var u usecase.Identity
	err := d.pool.QueryRow(ctx, `SELECT a.player_id,p.alias,coalesce(p.club_id,''),a.admin FROM sessions s JOIN accounts a USING(player_id) JOIN players p ON p.id=a.player_id WHERE a.workspace=$1 AND s.digest=$2 AND s.expires_at>now()`, w, token).Scan(&u.ID, &u.Alias, &u.ClubID, &u.Admin)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return u, err
}
func (d *Database) GameEvent(ctx context.Context, w, id string) (string, error) {
	var event string
	err := d.pool.QueryRow(ctx, "SELECT event_id FROM games WHERE club_id=$1 AND id=$2 AND deleted_at IS NULL", w, id).Scan(&event)
	return event, err
}
