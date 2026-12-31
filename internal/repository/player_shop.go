package repository

import (
	"context"

	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
)

func purchasesFor(ctx context.Context, tx pgx.Tx, player string) ([]usecase.ProfileItem, error) {
	rows, err := tx.Query(ctx, "SELECT category,item,price FROM profile_purchases WHERE player_id=$1", player)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.ProfileItem, error) {
		var p usecase.ProfileItem
		err := row.Scan(&p.Category, &p.Key, &p.Price)
		return p, err
	})
}

func (d *Database) PlayerShop(ctx context.Context, w, player string, choice *usecase.ProfileSelection) (usecase.PlayerShop, error) {
	var empty usecase.PlayerShop
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	query := "SELECT appearance FROM players WHERE workspace=$1 AND id=$2 AND merged_into IS NULL"
	if choice != nil {
		// Serialize spending with other purchases and normal profile edits.
		// Read committed observes the preceding buyer's debit after the lock.
		options = pgx.TxOptions{IsoLevel: pgx.ReadCommitted}
		query += " FOR UPDATE"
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
	var current *usecase.ProfileAppearance
	if err = tx.QueryRow(ctx, query, w, player).Scan(&current); err != nil {
		return empty, directoryError(err)
	}
	shop, err := playerFunds(ctx, tx, w, player)
	if err != nil {
		return empty, err
	}
	catalog, err := readCatalog(ctx, tx, w)
	if err != nil {
		return empty, err
	}
	shop.ApplyCatalog(catalog)
	if choice == nil {
		return shop, tx.Commit(ctx)
	}
	look, charge, err := shop.Select(*choice, current)
	if err != nil {
		return empty, err
	}
	if charge > 0 {
		if _, err = tx.Exec(ctx, "INSERT INTO profile_purchases(player_id,category,item,price) VALUES($1,$2,$3,$4)", player, choice.Category, choice.Key, charge); err != nil {
			return empty, err
		}
	}
	if current == nil || *current != look {
		if _, err = tx.Exec(ctx, "UPDATE players SET appearance=$3 WHERE workspace=$1 AND id=$2", w, player, look); err != nil {
			return empty, err
		}
	}
	return empty, tx.Commit(ctx)
}

func playerFunds(ctx context.Context, tx pgx.Tx, w string, player string) (usecase.PlayerShop, error) {
	var empty usecase.PlayerShop
	purchases, err := purchasesFor(ctx, tx, player)
	if err != nil {
		return empty, err
	}
	rows, err := tx.Query(ctx, historySelect+rewardGames+` AND c.elo_verified AND g.state->>'outcome' IS NOT NULL
 AND g.state->'players' @> jsonb_build_array(jsonb_build_object('profileId',$2::text))`, w, player)
	if err != nil {
		return empty, err
	}
	defer rows.Close()
	earned := 0
	for rows.Next() {
		game, err := readRecord(rows, true)
		if err != nil {
			return empty, err
		}
		earned += usecase.PlayerGamePoints(&game, player)
	}
	if err = rows.Err(); err != nil {
		return empty, err
	}
	delta, err := adjustments(ctx, tx, w, "player", player)
	if err != nil {
		return empty, err
	}
	shop := usecase.NewPlayerShop(earned+delta, purchases)
	return shop, nil
}
