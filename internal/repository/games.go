package repository

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
	"github.com/jackc/pgx/v5"
)

//go:embed games_schema.sql
var gamesSchema string

func (d *Database) EnsureGamesSchema(ctx context.Context) error {
	_, err := d.pool.Exec(ctx, gamesSchema)
	return err
}

type gameScanner interface{ Scan(...any) error }

func scanGame(row gameScanner) (usecase.GameRecord, error) {
	var game usecase.GameRecord
	var state []byte
	err := row.Scan(&game.ID, &game.Number, &game.Revision, &state, &game.State.EventID)
	if errors.Is(err, pgx.ErrNoRows) {
		return game, usecase.ErrGameNotFound
	}
	if err != nil {
		return game, err
	}
	if err := json.Unmarshal(state, &game.State); err != nil {
		return game, fmt.Errorf("decode game state: %w", err)
	}
	return game, nil
}

func (d *Database) CreateGame(ctx context.Context, club string, state judge.State) (usecase.GameRecord, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return usecase.GameRecord{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `SELECT id FROM active_events WHERE workspace=$1 AND kind='ratings' AND id=$2 FOR UPDATE`, club, state.EventID).Scan(&state.EventID)
	if err != nil {
		return usecase.GameRecord{}, directoryError(err)
	}
	game, err := insertGame(ctx, tx, club, state)
	if err != nil {
		return usecase.GameRecord{}, err
	}
	return game, tx.Commit(ctx)
}

func insertGame(ctx context.Context, tx pgx.Tx, club string, state judge.State) (usecase.GameRecord, error) {
	encoded, err := json.Marshal(state)
	if err != nil {
		return usecase.GameRecord{}, err
	}
	game, err := scanGame(tx.QueryRow(ctx, `
		INSERT INTO games (id, club_id, event_id, number, state)
		SELECT $1, $2, $4, COALESCE(MAX(number), 0) + 1, $3::jsonb FROM games WHERE event_id = $4
		RETURNING id, number, revision, state, event_id`, strings.ToLower(rand.Text()), club, string(encoded), state.EventID))
	if err != nil {
		return usecase.GameRecord{}, err
	}

	return game, nil
}

func (d *Database) ListGames(ctx context.Context, club string) ([]usecase.GameRecord, error) {
	visible := []string{}
	for event, ok := range usecase.Rights(ctx).Judge {
		if ok {
			visible = append(visible, event)
		}
	}
	rows, err := d.pool.Query(ctx, `SELECT id, number, revision, state, event_id FROM active_games WHERE club_id = $1 AND deleted_at IS NULL AND (event_id=ANY($2::text[]) OR NOT EXISTS(SELECT FROM events e WHERE e.id=event_id AND e.tournament->'Settings'->>'Hidden'='true')) ORDER BY created_at DESC, number DESC`, club, visible)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	games := []usecase.GameRecord{}
	for rows.Next() {
		game, err := scanGame(rows)
		if err != nil {
			return nil, err
		}
		games = append(games, game)
	}
	return games, rows.Err()
}

func (d *Database) GetGame(ctx context.Context, club, id string) (usecase.GameRecord, error) {
	return scanGame(d.pool.QueryRow(ctx, `SELECT id, number, revision, state, event_id FROM active_games WHERE club_id = $1 AND id = $2 AND deleted_at IS NULL`, club, id))
}

func (d *Database) DeleteGame(ctx context.Context, club, id string) error {
	result, err := d.pool.Exec(ctx, `
		UPDATE games SET deleted_at = CURRENT_TIMESTAMP
		WHERE club_id = $1 AND id = $2 AND deleted_at IS NULL AND coalesce(state->>'round','0')='0'`, club, id)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return usecase.ErrGameNotFound
	}
	return nil
}

func (d *Database) UpdateGame(ctx context.Context, club, id string, revision int, mutate func(*judge.State, usecase.PreviousSeating) error) (usecase.GameRecord, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return usecase.GameRecord{}, err
	}
	defer tx.Rollback(ctx)
	game, err := scanGame(tx.QueryRow(ctx, `SELECT id, number, revision, state, event_id FROM active_games WHERE club_id = $1 AND id = $2 AND deleted_at IS NULL FOR UPDATE`, club, id))
	if err != nil {
		return game, err
	}
	if game.State.Round > 0 {
		var closed bool
		if err = tx.QueryRow(ctx, "SELECT coalesce(tournament->>'Closed','false')='true' FROM active_events WHERE id=$1", game.State.EventID).Scan(&closed); err != nil {
			return game, err
		}
		if closed || game.State.Players[0].ProfileID == "" {
			return game, usecase.ErrGameForbidden
		}
	}
	if game.Revision != revision {
		return usecase.GameRecord{}, usecase.ErrGameConflict
	}
	previous := func() ([]judge.Player, error) {
		// Tournament numbers include parallel tables. Only read an earlier round at this table.
		source, err := scanGame(tx.QueryRow(ctx, `
            SELECT id, number, revision, state, event_id FROM active_games
            WHERE club_id=$1 AND event_id=$2 AND number<$3 AND deleted_at IS NULL
              AND ($4::int=0 OR ((state->>'round')::int=$4-1 AND (state->>'table')::int=$5))
            ORDER BY number DESC LIMIT 1 FOR SHARE`,
			club, game.State.EventID, game.Number, game.State.Round, game.State.Table))
		if errors.Is(err, usecase.ErrGameNotFound) {
			return nil, judge.ErrNoSeating
		}
		if err != nil {
			return nil, err
		}
		return source.State.Players, nil
	}
	if err := mutate(&game.State, previous); err != nil {
		return usecase.GameRecord{}, err
	}
	encoded, err := json.Marshal(game.State)
	if err != nil {
		return usecase.GameRecord{}, err
	}
	_, err = tx.Exec(ctx, `UPDATE games SET state = $1::jsonb, revision = revision + 1 WHERE club_id = $2 AND id = $3`, string(encoded), club, id)
	if err != nil {
		return usecase.GameRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return usecase.GameRecord{}, err
	}
	game.Revision++
	return game, nil
}
