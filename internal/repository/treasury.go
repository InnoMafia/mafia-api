package repository

import (
	"context"
	"errors"
	"time"

	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
)

// Resolve membership against the log sequence at the first result. Reopening
// a game or transferring a player must not move earlier rewards between clubs.
const rewardGames = ` AND NOT EXISTS (SELECT 1 FROM shop_excluded_games old WHERE old.game_id=g.id) `

const treasurySelect = `
WITH finished AS (
 SELECT DISTINCT ON (target) target, id, happened
 FROM activity_log WHERE workspace=$1 AND entity='games' AND current_value->>'outcome' IS NOT NULL
 ORDER BY target,id
), memberships AS (
 SELECT target, current_value->>'club_id' AS club, id AS joined,
 lead(id) OVER (PARTITION BY target ORDER BY id) AS departed
 FROM activity_log WHERE workspace=$1 AND entity='players' AND current_value ? 'club_id'
), members AS MATERIALIZED (
 SELECT target,joined,departed FROM memberships WHERE club=$2
)
` + historyColumns + `, e.club_id=$2, e.kind='tournaments',
 coalesce(f.happened,g.created_at), m.ids ` + treasuryFrom + `
 AND c.elo_verified AND g.state->>'outcome' IS NOT NULL
 AND (e.club_id=$2 OR cardinality(m.ids)>0)
 ORDER BY coalesce(f.happened,g.created_at) DESC,g.id DESC`

const treasuryFrom = historyTables + `
 LEFT JOIN finished f ON f.target=g.id
 CROSS JOIN LATERAL (
 SELECT array_agg(seat->>'profileId') AS ids FROM jsonb_array_elements(g.state->'players') seat
 JOIN members h ON h.target=seat->>'profileId' AND h.joined<=f.id AND (h.departed IS NULL OR h.departed>f.id)
 ) m ` + historyWhere + rewardGames

func (d *Database) ClubFunds(ctx context.Context, w, club, player string, choice *usecase.StyleSelection) (usecase.Treasury, error) {
	var empty usecase.Treasury
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	query := clubColumns + ` FROM clubs c JOIN players p ON p.workspace=c.workspace AND p.club_id=c.id
 WHERE c.workspace=$1 AND c.id=$2 AND c.deleted_at IS NULL AND p.id=$3 AND p.merged_into IS NULL`
	if choice != nil {
		// Serialize spending with changes of ownership. After waiting for this lock
		// READ COMMITTED sees all purchases by the previous holder.
		options = pgx.TxOptions{IsoLevel: pgx.ReadCommitted}
		query += " AND c.owner_id=p.id FOR UPDATE OF c"
	}
	tx, err := d.pool.BeginTx(ctx, options)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback(ctx)
	if choice != nil {
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(hashtextextended($1,0))", w); err != nil {
			return empty, err
		}
	}
	var created time.Time
	var resetAt *time.Time
	var active string
	err = tx.QueryRow(ctx, query, w, club, player).Scan(&active, &resetAt, &created)
	if errors.Is(err, pgx.ErrNoRows) {
		return empty, usecase.ErrGameForbidden
	}
	if err != nil {
		return empty, err
	}
	balance, err := clubFunds(ctx, tx, w, club, active, resetAt, created)
	if err != nil {
		return empty, err
	}
	catalog, err := readCatalog(ctx, tx, w)
	if err != nil {
		return empty, err
	}
	balance.ApplyCatalog(catalog)
	if choice == nil {
		return balance, tx.Commit(ctx)
	}
	charge, err := balance.Charge(*choice)
	if err != nil {
		return empty, err
	}
	if charge > 0 {
		_, err = tx.Exec(ctx, `INSERT INTO club_style_purchases(workspace,club_id,style,price,purchased_by) VALUES($1,$2,$3,$4,$5)`, w, club, choice.Key, charge, player)
		if err != nil {
			return empty, err
		}
	}
	if active != choice.Key {
		_, err = tx.Exec(ctx, "UPDATE clubs SET club_style=$3 WHERE workspace=$1 AND id=$2", w, club, choice.Key)
		if err != nil {
			return empty, err
		}
	}
	return empty, tx.Commit(ctx)
}

const clubColumns = `SELECT c.club_style,(SELECT started_at FROM shop_reset),coalesce(
 (SELECT min(happened) FROM activity_log WHERE workspace=$1 AND entity='clubs' AND target=$2 AND operation='INSERT'),
 (SELECT min(created_at) FROM events WHERE workspace=$1 AND club_id=$2), now())
`

func clubFunds(ctx context.Context, tx pgx.Tx, w string, club, active string, resetAt *time.Time, created time.Time) (usecase.Treasury, error) {
	var empty usecase.Treasury
	purchases := map[string]int{}
	rows, err := tx.Query(ctx, "SELECT style,price FROM club_style_purchases WHERE workspace=$1 AND club_id=$2", w, club)
	if err != nil {
		return empty, err
	}
	var key string
	var price int
	_, err = pgx.ForEachRow(rows, []any{&key, &price}, func() error { purchases[key] = price; return nil })
	if err != nil {
		return empty, err
	}
	rows, err = tx.Query(ctx, treasurySelect, w, club)
	if err != nil {
		return empty, err
	}
	games, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.TreasuryGame, error) {
		var g usecase.TreasuryGame
		record, err := readRecord(row, true, &g.Hosted, &g.Tournament, &g.FinishedAt, &g.Members)
		g.GameRecord = record
		return g, err
	})
	if err != nil {
		return empty, err
	}
	var since time.Time
	if resetAt != nil {
		since = *resetAt
	}
	balance := usecase.ClubBalance(created, time.Now(), since, games, active, purchases)
	delta, err := adjustments(ctx, tx, w, "club", club)
	if err != nil {
		return empty, err
	}
	net := balance.Balance - balance.Shortfall + delta
	balance.Balance = max(0, net)
	balance.Shortfall = max(0, -net)
	return balance, nil
}
