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

func scanGame(row gameScanner) (usecase.GameRecord, error) { return readRecord(row, false) }
func readRecord(row gameScanner, meta bool, extra ...any) (usecase.GameRecord, error) {
	var game usecase.GameRecord
	var state []byte
	args := []any{&game.ID, &game.Number, &game.Revision, &state, &game.State.EventID, &game.CreatedAt}
	if meta {
		args = append(args, &game.JudgeID, &game.EventName, &game.ClubName, &game.Archived, &game.Closed, &game.AnnulReason, &game.CiEnabled, &game.CiStages, &game.EloVerified, &game.EloHidden, &game.EloTest, &game.EloAccounts)
	}
	err := row.Scan(append(args, extra...)...)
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
	err = tx.QueryRow(ctx, `SELECT id FROM active_events WHERE workspace=$1 AND kind='ratings' AND NOT rating_closed AND id=$2 FOR UPDATE`, club, state.EventID).Scan(&state.EventID)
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
	judgeID := ""
	if state.Round == 0 {
		judgeID = usecase.Rights(ctx).ID
	}
	game, err := scanGame(tx.QueryRow(ctx, `
		INSERT INTO games (id, club_id, event_id, number, state,judge_id)
		SELECT $1, $2, $4, COALESCE(MAX(number), 0) + 1, $3::jsonb,nullif($5,'') FROM games WHERE event_id = $4
		RETURNING id, number, revision, state, event_id, created_at`, strings.ToLower(rand.Text()), club, string(encoded), state.EventID, judgeID))
	if err != nil {
		return usecase.GameRecord{}, err
	}

	return game, nil
}

// The public history must never be used to authorize writes to archived games.
const historyColumns = `SELECT g.id,g.number,g.revision,g.state,g.event_id,g.created_at,
 coalesce(g.judge_id,''),coalesce(g.event_name,e.name),coalesce(g.club_name,c.name),
 e.deleted_at IS NOT NULL OR c.deleted_at IS NOT NULL,
 e.rating_closed OR coalesce(e.tournament->>'Closed','false')='true',coalesce(g.annul_reason,''), e.ci_enabled, CASE WHEN e.ci_enabled THEN e.tournament->'Stages' END,
 c.elo_verified, coalesce(e.tournament#>>'{Settings,Hidden}','false')='true',
 coalesce(e.tournament#>>'{Settings,Test}','false')='true',
 CASE WHEN c.elo_verified AND g.state->>'outcome' IS NOT NULL THEN
 (SELECT count(DISTINCT a.player_id)=10 FROM jsonb_array_elements(g.state->'players') seat
 JOIN accounts a ON a.player_id=seat->>'profileId' AND a.workspace=g.club_id)
 ELSE false END`
const historyTables = ` FROM games g JOIN events e ON e.id=g.event_id AND e.workspace=g.club_id
 JOIN clubs c ON c.id=e.club_id AND c.workspace=e.workspace`
const historyWhere = ` WHERE g.club_id=$1 AND g.deleted_at IS NULL `
const historySelect = historyColumns + historyTables + historyWhere

func (d *Database) ListGames(ctx context.Context, club string) ([]usecase.GameRecord, error) {
	visible := []string{}
	p := usecase.Rights(ctx)
	for event, ok := range p.Manage {
		if ok {
			visible = append(visible, event)
		}
	}
	for id, ok := range p.Organizer {
		if ok {
			visible = append(visible, id)
		}
	}
	for id := range p.Extra {
		if p.Has(id, "publish") {
			visible = append(visible, id)
		}
	}
	rows, err := d.pool.Query(ctx, historySelect+`
 AND ((e.deleted_at IS NULL AND c.deleted_at IS NULL AND g.event_id=ANY($2::text[]))
 OR (coalesce(e.tournament->'Settings'->>'Hidden','false')<>'true'
 AND ((e.deleted_at IS NULL AND c.deleted_at IS NULL) OR g.state->>'outcome' IS NOT NULL)))
 ORDER BY g.created_at DESC,g.number DESC,g.id DESC`, club, visible)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	games := []usecase.GameRecord{}
	for rows.Next() {
		game, err := readRecord(rows, true)
		if err != nil {
			return nil, err
		}
		games = append(games, game)
	}
	return games, rows.Err()
}

// PlayerEventGames is scoped to an authorised broadcast result. Only the
// first-night victim needs an event distance, even for a hidden tournament.
func (d *Database) PlayerEventGames(ctx context.Context, w, event, player string) ([]usecase.GameRecord, error) {
	rows, err := d.pool.Query(ctx, historySelect+` AND g.event_id=$2 AND g.state->>'outcome' IS NOT NULL
 AND g.state->'players' @> jsonb_build_array(jsonb_build_object('profileId',$3::text))`, w, event, player)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.GameRecord, error) { return readRecord(row, true) })
}

func (d *Database) GetGame(ctx context.Context, club, id string) (usecase.GameRecord, error) {
	return readRecord(d.pool.QueryRow(ctx, historySelect+" AND g.id=$2 AND e.deleted_at IS NULL AND c.deleted_at IS NULL", club, id), true)
}

func (d *Database) DeleteGame(ctx context.Context, club, id string) error {
	result, err := d.pool.Exec(ctx, `
		UPDATE games SET deleted_at = CURRENT_TIMESTAMP
		WHERE club_id = $1 AND id = $2 AND deleted_at IS NULL AND state->>'outcome' IS NULL AND coalesce(state->>'round','0')='0' AND event_id IN (SELECT id FROM active_events WHERE NOT rating_closed)`, club, id)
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
	game, err := scanGame(tx.QueryRow(ctx, `SELECT id, number, revision, state, event_id, created_at FROM active_games WHERE club_id = $1 AND id = $2 AND deleted_at IS NULL FOR UPDATE`, club, id))
	if err != nil {
		return game, err
	}
	{
		var closed bool
		if err = tx.QueryRow(ctx, "SELECT rating_closed OR coalesce(tournament->>'Closed','false')='true' FROM active_events WHERE id=$1", game.State.EventID).Scan(&closed); err != nil {
			return game, err
		}
		if closed || game.State.Excluded || (game.State.Round > 0 && game.State.Players[0].ProfileID == "") {
			return game, usecase.ErrGameForbidden
		}
	}
	if game.Revision != revision {
		return usecase.GameRecord{}, usecase.ErrGameConflict
	}
	previous := func() ([]judge.Player, error) {
		// Tournament numbers include parallel tables. Only read an earlier round at this table.
		source, err := scanGame(tx.QueryRow(ctx, `
            SELECT id, number, revision, state, event_id, created_at FROM active_games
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
	finished := game.State.Outcome != nil
	if err := mutate(&game.State, previous); err != nil {
		return usecase.GameRecord{}, err
	}
	if finished && game.State.Outcome == nil && usecase.Rights(ctx).ID != "" {
		return game, usecase.ErrGameForbidden
	}
	encoded, err := json.Marshal(game.State)
	if err != nil {
		return usecase.GameRecord{}, err
	}
	_, err = tx.Exec(ctx, `UPDATE games SET state = $1::jsonb, revision = revision + 1,
 judge_id=coalesce(judge_id,nullif($4,'')) WHERE club_id = $2 AND id = $3`, string(encoded), club, id, usecase.Rights(ctx).ID)
	if err != nil {
		return usecase.GameRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return usecase.GameRecord{}, err
	}
	game.Revision++
	return game, nil
}
