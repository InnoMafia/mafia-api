package repository

import (
	"context"
	"crypto/rand"
	"github.com/jackc/pgx/v5"
)

func saveLogo(ctx context.Context, tx pgx.Tx, w, scope, id string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO media(workspace,scope,target,version,content) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(workspace,scope,target) DO UPDATE SET version=excluded.version,content=excluded.content`, w, scope, id, rand.Text(), data)
	return err
}
func (d *Database) StoreMedia(ctx context.Context, w, scope, id string, data []byte) error {
	if len(data) == 0 {
		_, err := d.pool.Exec(ctx, "DELETE FROM media WHERE workspace=$1 AND scope=$2 AND target=$3", w, scope, id)
		return err
	}
	var target string
	err := d.pool.QueryRow(ctx, `INSERT INTO media(workspace,scope,target,version,content)
 SELECT $1,$2,$3,$4,$5 WHERE ($2='club' AND EXISTS(SELECT 1 FROM active_clubs WHERE workspace=$1 AND id=$3 FOR KEY SHARE))
 OR ($2='player' AND EXISTS(SELECT 1 FROM players WHERE workspace=$1 AND id=$3 FOR KEY SHARE))
 OR ($2 IN ('sponsor1','sponsor2') AND EXISTS(SELECT 1 FROM active_events WHERE workspace=$1 AND id=$3 AND kind='tournaments' FOR KEY SHARE))
 OR ($2 IN ('rating','tournament') AND EXISTS(SELECT 1 FROM active_events WHERE workspace=$1 AND id=$3 AND kind=$2||'s' FOR KEY SHARE))
 ON CONFLICT(workspace,scope,target) DO UPDATE SET version=excluded.version,content=excluded.content RETURNING target`, w, scope, id, rand.Text(), data).Scan(&target)
	return directoryError(err)
}
func (d *Database) Media(ctx context.Context, w, version string) ([]byte, error) {
	var data []byte
	err := d.pool.QueryRow(ctx, "SELECT content FROM media WHERE workspace=$1 AND version=$2", w, version).Scan(&data)
	return data, err
}
