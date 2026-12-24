package repository

import (
	"context"
	"crypto/rand"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

const frameQuery = `SELECT token,scene,coalesce(game_id,''),event_id,e.name,e.club_id FROM channels c JOIN active_events e ON e.id=c.event_id WHERE e.workspace=$1 AND e.kind='tournaments' AND `

func (d *Database) Channel(ctx context.Context, w, event, action, game, scene string) (usecase.Channel, error) {
	var c usecase.Channel
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return c, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO channels(event_id,token) SELECT id,$3 FROM active_events WHERE workspace=$1 AND id=$2 AND kind='tournaments' ON CONFLICT DO NOTHING`, w, event, rand.Text()+rand.Text())
	if err != nil {
		return c, err
	}
	if action == "take" {
		_, err = tx.Exec(ctx, "UPDATE channels SET game_id=nullif($1,''),scene=$2 WHERE event_id=$3", game, scene, event)
	} else if action == "rotate" {
		_, err = tx.Exec(ctx, "UPDATE channels SET token=$1 WHERE event_id=$2", rand.Text()+rand.Text(), event)
	}
	if err != nil {
		return c, err
	}
	err = tx.QueryRow(ctx, frameQuery+"event_id=$2", w, event).Scan(&c.Token, &c.Scene, &c.Game, &c.Event, &c.Title, &c.Club)
	if err != nil {
		return c, err
	}
	return c, tx.Commit(ctx)
}
func (d *Database) Live(ctx context.Context, w, token string) (usecase.Channel, error) {
	var c usecase.Channel
	err := d.pool.QueryRow(ctx, frameQuery+"token=$2 AND (scene<>'result' OR e.tournament->'Settings'->>'Hidden' IS DISTINCT FROM 'true')", w, token).Scan(&c.Token, &c.Scene, &c.Game, &c.Event, &c.Title, &c.Club)
	if err != nil {
		return c, usecase.ErrGameNotFound
	}
	return c, nil
}
