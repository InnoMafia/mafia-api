package repository

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"

	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
)

const frameQuery = `SELECT token,scene,coalesce(game_id,''),event_id,e.name,e.club_id,c.slot,c.settings,
 coalesce(e.tournament->'Settings'->>'Hidden','false')='true',e.kind
 FROM valid_channels c JOIN active_events e ON e.id=c.event_id WHERE e.workspace=$1 AND `

func readChannel(row pgx.Row) (usecase.Channel, error) {
	c := usecase.Channel{Settings: usecase.DefaultHUD()}
	var raw []byte
	err := row.Scan(&c.Token, &c.Scene, &c.Game, &c.Event, &c.Title, &c.Club, &c.Slot, &raw, &c.Hidden, &c.Kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, usecase.ErrGameNotFound
	}
	if err == nil {
		err = json.Unmarshal(raw, &c.Settings)
	}
	return c, err
}

func (d *Database) Channel(ctx context.Context, w, event, action, game, scene string, opt usecase.StudioOptions) (usecase.Channel, error) {
	// Read-only refreshes and previews normally need no row lock.
	if action == "read" || action == "preview" {
		current, err := readChannel(d.pool.QueryRow(ctx, frameQuery+"event_id=$2 AND slot=$3", w, event, opt.Slot))
		if !errors.Is(err, usecase.ErrGameNotFound) {
			return current, err
		}
	}
	var c usecase.Channel
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return c, err
	}
	defer tx.Rollback(ctx)
	// Replace expired links independently for every table.
	_, err = tx.Exec(ctx, `INSERT INTO channels(event_id,slot,token)
 SELECT id,$3,$4 FROM active_events WHERE workspace=$1 AND id=$2 AND ($3::integer=0 OR kind='tournaments')
 ON CONFLICT(event_id,slot) DO UPDATE SET token=excluded.token,issued_at=now(),scene='off',game_id=NULL,settings='{}'
 WHERE NOT EXISTS (SELECT FROM valid_channels v WHERE v.token=channels.token)`, w, event, opt.Slot, rand.Text()+rand.Text())
	if err != nil {
		return c, err
	}
	switch action {
	case "take":
		_, err = tx.Exec(ctx, `UPDATE channels SET game_id=nullif($1,''),scene=$2 WHERE event_id=$3 AND slot=$4`, game, scene, event, opt.Slot)
	case "rotate":
		_, err = tx.Exec(ctx, `UPDATE channels SET token=$1,issued_at=now() WHERE event_id=$2 AND slot=$3`, rand.Text()+rand.Text(), event, opt.Slot)
	case "settings":
		// Never turn a previously shared hall link into a link with private information.
		_, err = tx.Exec(ctx, `UPDATE channels SET settings=$1::jsonb,
 token=CASE WHEN coalesce(settings->>'mode','hall') IS DISTINCT FROM $2 THEN $3 ELSE token END
 WHERE event_id=$4 AND slot=$5`, opt.Settings, opt.Settings.Mode, rand.Text()+rand.Text(), event, opt.Slot)
	}
	if err != nil {
		return c, err
	}
	c, err = readChannel(tx.QueryRow(ctx, frameQuery+"event_id=$2 AND slot=$3", w, event, opt.Slot))
	if err != nil {
		return c, err
	}
	return c, tx.Commit(ctx)
}

func (d *Database) Live(ctx context.Context, w, token string) (usecase.Channel, error) {
	return readChannel(d.pool.QueryRow(ctx, frameQuery+"token=$2", w, token))
}

func (d *Database) NextLiveGame(ctx context.Context, w, event string, table, round int) (string, error) {
	var id string
	err := d.pool.QueryRow(ctx, `SELECT id FROM active_games WHERE club_id=$1 AND event_id=$2
 AND (state->>'table')::integer=$3 AND (state->>'round')::integer>$4
 AND state->>'activityStarted'='true' AND coalesce(state->>'excluded','false')!='true'
 ORDER BY (state->>'round')::integer DESC LIMIT 1`, w, event, table, round).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (d *Database) SetClock(ctx context.Context, w, id string, t usecase.SpeechClock) error {
	_, err := d.pool.Exec(ctx, `INSERT INTO speech_clocks(game_id,speaker,remaining_ms,running)
 SELECT id,$3,$4,$5 FROM active_games WHERE club_id=$1 AND id=$2 AND state->>'outcome' IS NULL
 ON CONFLICT(game_id) DO UPDATE SET speaker=excluded.speaker,remaining_ms=excluded.remaining_ms,
 running=excluded.running,changed_at=now()`, w, id, t.Speaker, t.Remaining, t.Running)
	return err
}
func (d *Database) Clock(ctx context.Context, id string) (*usecase.SpeechClock, error) {
	var t usecase.SpeechClock
	err := d.pool.QueryRow(ctx, `SELECT speaker,greatest(0,remaining_ms-CASE WHEN running
 THEN (extract(epoch from now()-changed_at)*1000)::integer ELSE 0 END),running
 FROM speech_clocks WHERE game_id=$1 AND changed_at>now()-interval '30 minutes'`, id).Scan(&t.Speaker, &t.Remaining, &t.Running)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && t.Remaining == 0 {
		return nil, nil
	}
	return &t, err
}
func (d *Database) BroadcastNames(ctx context.Context, w string, ids []string) (map[string]string, error) {
	rows, err := d.pool.Query(ctx, "SELECT id,name FROM players WHERE workspace=$1 AND id=ANY($2)", w, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		names[id] = name
	}
	return names, rows.Err()
}
