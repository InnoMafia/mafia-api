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
	if admin {
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", w); err != nil {
			return "", err
		}
		var exists bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM accounts WHERE workspace=$1 AND admin)", w).Scan(&exists); err != nil {
			return "", err
		}
		if exists {
			return "", usecase.ErrLogin
		}
	}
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
	err := d.pool.QueryRow(ctx, `SELECT a.player_id,a.salt,a.digest FROM accounts a JOIN players p ON p.id=a.player_id WHERE a.workspace=$1 AND a.email=$2 AND NOT a.blocked AND p.merged_into IS NULL`, w, email).Scan(&id, &salt, &hash)
	return id, salt, hash, err
}
func (d *Database) Login(ctx context.Context, id string, token, old []byte) error {
	tag, err := d.pool.Exec(ctx, `WITH expired AS (DELETE FROM sessions WHERE expires_at<now() OR digest=$3)
 INSERT INTO sessions(player_id,digest,expires_at) SELECT player_id,$2,now()+interval '7 days' FROM accounts WHERE player_id=$1 AND NOT blocked FOR SHARE`, id, token, old)
	if err == nil && tag.RowsAffected() != 1 {
		return usecase.ErrLogin
	}
	return err
}
func (d *Database) Logout(ctx context.Context, token []byte) error {
	_, err := d.pool.Exec(ctx, "DELETE FROM sessions WHERE digest=$1", token)
	return err
}
func (d *Database) Identify(ctx context.Context, w string, token []byte) (usecase.Identity, error) {
	var u usecase.Identity
	err := d.pool.QueryRow(ctx, `SELECT a.player_id,p.alias,coalesce(p.club_id,''),a.admin,a.email FROM sessions s JOIN accounts a USING(player_id) JOIN players p ON p.id=a.player_id WHERE a.workspace=$1 AND s.digest=$2 AND s.expires_at>now() AND NOT a.blocked AND p.merged_into IS NULL`, w, token).Scan(&u.ID, &u.Alias, &u.ClubID, &u.Admin, &u.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return u, err
}
func (d *Database) UpdateEmail(ctx context.Context, w string, user usecase.Identity, email string, session []byte) error {
	tag, err := d.pool.Exec(ctx, `UPDATE accounts a SET email=$4 WHERE workspace=$1 AND player_id=$2 AND email=$3 AND NOT blocked
 AND EXISTS(SELECT FROM sessions s WHERE s.player_id=a.player_id AND s.digest=$5 AND s.expires_at>now())
 AND EXISTS(SELECT FROM players p WHERE p.id=a.player_id AND p.merged_into IS NULL)`, w, user.ID, user.Email, email, session)
	if err != nil {
		return directoryError(err)
	}
	if tag.RowsAffected() != 1 {
		return usecase.ErrLogin
	}
	return nil
}
