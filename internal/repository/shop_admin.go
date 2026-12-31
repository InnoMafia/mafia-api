package repository

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
)

func readCatalog(ctx context.Context, db querier, w string) (map[string]usecase.ShopSetting, error) {
	catalog := usecase.DefaultCatalog()
	rows, err := db.Query(ctx, "SELECT id,title,price,hidden,color,revision,deleted,frame_style FROM shop_catalog WHERE workspace=$1", w)
	if err != nil {
		return nil, err
	}
	var id string
	var item usecase.ShopSetting
	_, err = pgx.ForEachRow(rows, []any{&id, &item.Title, &item.Price, &item.Hidden, &item.Color, &item.Revision, &item.Deleted, &item.FrameStyle}, func() error {
		catalog[id] = item
		return nil
	})
	return catalog, err
}

func configureItem(ctx context.Context, tx pgx.Tx, w string, c usecase.AdminCommand) error {
	catalog, err := readCatalog(ctx, tx, w)
	if err != nil {
		return err
	}
	current, exists := catalog[c.Target]
	item := c.Setting
	item.Deleted = false
	if c.Action == "createItem" {
		if exists {
			return usecase.ErrAdminConflict
		}
	} else {
		if !exists || current.Revision != c.Revision || current.Deleted != (c.Action == "restoreItem") {
			return usecase.ErrAdminConflict
		}
		if c.Action == "deleteItem" || c.Action == "restoreItem" {
			item = current
			item.Deleted = c.Action == "deleteItem"
		}
	}
	err = changed(tx.Exec(ctx, `INSERT INTO shop_catalog(workspace,id,title,price,hidden,color,revision,deleted,frame_style)
 VALUES($1,$2,$3,$4,$5,$6,1,$8,$9)
 ON CONFLICT(workspace,id) DO UPDATE SET title=excluded.title, price=excluded.price,
 hidden=excluded.hidden,color=excluded.color,deleted=excluded.deleted,frame_style=excluded.frame_style,
 revision=shop_catalog.revision+1 WHERE shop_catalog.revision=$7`,
		w, c.Target, item.Title, item.Price, item.Hidden, item.Color, c.Revision, item.Deleted, item.FrameStyle))
	if err != nil {
		return err
	}
	if c.ResetImage {
		_, err = tx.Exec(ctx, "DELETE FROM media WHERE workspace=$1 AND scope='shop' AND target=$2", w, c.Target)
	} else if len(c.Image) > 0 {
		_, err = tx.Exec(ctx, `INSERT INTO media(workspace,scope,target,version,content) VALUES($1,'shop',$2,$3,$4)
 ON CONFLICT(workspace,scope,target) DO UPDATE SET version=excluded.version,content=excluded.content`, w, c.Target, rand.Text(), c.Image)
	}
	return err
}

func adjustments(ctx context.Context, tx pgx.Tx, w, kind, id string) (int, error) {
	var amount int
	err := tx.QueryRow(ctx, "SELECT coalesce(sum(amount),0) FROM wallet_adjustments WHERE workspace=$1 AND kind=$2 AND target=$3", w, kind, id).Scan(&amount)
	return amount, err
}

// Use the same rewards, purchase prices and account locks as both storefronts.
func walletNet(ctx context.Context, tx pgx.Tx, w, kind, id string, lock bool) (int, error) {
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	if kind == "player" {
		if err := tx.QueryRow(ctx, "SELECT id FROM players WHERE workspace=$1 AND id=$2 AND merged_into IS NULL"+suffix, w, id).Scan(&id); err != nil {
			return 0, err
		}
		shop, err := playerFunds(ctx, tx, w, id)
		return shop.Balance - shop.Shortfall, err
	}
	var active string
	var reset *time.Time
	var created time.Time
	if err := tx.QueryRow(ctx, clubColumns+" FROM active_clubs c WHERE c.workspace=$1 AND c.id=$2"+suffix, w, id).Scan(&active, &reset, &created); err != nil {
		return 0, err
	}
	t, err := clubFunds(ctx, tx, w, id, active, reset, created)
	return t.Balance - t.Shortfall, err
}

func manageShop(ctx context.Context, tx pgx.Tx, w, actor string, c usecase.AdminCommand) (map[string]any, error) {
	result := map[string]any{}
	kind, id, _ := strings.Cut(c.Target, ":")
	switch c.Action {
	case "createItem", "configureItem", "deleteItem", "restoreItem":
		result["id"] = c.Target
		return result, configureItem(ctx, tx, w, c)
	case "wallets":
		wallets := make([]map[string]any, 0, len(c.IDs))
		for _, id := range c.IDs {
			net, err := walletNet(ctx, tx, w, kind, id, false)
			if err != nil {
				return nil, err
			}
			wallets = append(wallets, map[string]any{"id": id, "net": net})
		}
		result["wallets"] = wallets
	case "walletHistory":
		err := tx.QueryRow(ctx, `SELECT jsonb_build_object('history',coalesce(jsonb_agg(to_jsonb(h) ORDER BY happened DESC),'[]')) FROM (
 SELECT a.created_at AS happened,a.amount,a.reason,p.alias AS actor,'' AS item
 FROM wallet_adjustments a JOIN players p ON p.id=a.actor WHERE a.workspace=$1 AND a.kind=$2 AND a.target=$3
 UNION ALL SELECT b.purchased_at,-b.price,'',p.alias,b.category||':'||b.item FROM profile_purchases b
 JOIN players p ON p.id=b.player_id WHERE $2='player' AND p.workspace=$1 AND p.id=$3
 UNION ALL SELECT b.purchased_at,-b.price,'',p.alias,'club:'||b.style FROM club_style_purchases b
 JOIN players p ON p.id=b.purchased_by WHERE $2='club' AND b.workspace=$1 AND b.club_id=$3
 ORDER BY happened DESC LIMIT 50) h`, w, kind, id).Scan(&result)
		return result, err
	case "adjustWallet":
		net, err := walletNet(ctx, tx, w, kind, id, true)
		if err != nil {
			return nil, err
		}
		var exists, same bool
		err = tx.QueryRow(ctx, `SELECT count(*)>0,coalesce(bool_and(kind=$3 AND target=$4 AND amount=$5 AND actor=$6 AND reason=$7),false)
 FROM wallet_adjustments WHERE workspace=$1 AND id=$2`, w, c.RequestID, kind, id, c.Amount, actor, c.Reason).Scan(&exists, &same)
		if err != nil {
			return nil, err
		}
		if same {
			return result, nil
		}
		if exists || net != *c.Expected || c.Amount < 0 && net+c.Amount < 0 || net+c.Amount > 1000000000 {
			return nil, usecase.ErrAdminConflict
		}
		_, err = tx.Exec(ctx, `INSERT INTO wallet_adjustments(workspace,id,kind,target,amount,actor,reason)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, w, c.RequestID, kind, id, c.Amount, actor, c.Reason)
		return result, err
	}
	return result, nil
}
