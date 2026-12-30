package repository

import (
	"context"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (d *Database) SavePlayer(ctx context.Context, w string, p usecase.Profile) error {
	if p.ID == "" {
		if usecase.Rights(ctx).ID != "" && !usecase.Rights(ctx).Admin && p.ClubID != "" {
			return usecase.ErrGameForbidden
		}
		_, err := d.pool.Exec(ctx, "INSERT INTO players(workspace,alias,name,city,club_id) VALUES ($1,$2,$3,$4,nullif($5,''))", w, p.Alias, p.Name, p.City, p.ClubID)
		return directoryError(err)
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var current string
	if err = tx.QueryRow(ctx, "SELECT coalesce(club_id,'') FROM players WHERE workspace=$1 AND id=$2 AND merged_into IS NULL FOR UPDATE", w, p.ID).Scan(&current); err != nil {
		return directoryError(err)
	}
	if p.Appearance != nil {
		purchases, err := purchasesFor(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		if !p.Appearance.CanEquip(purchases) {
			return usecase.ErrGameForbidden
		}
	}
	if current != p.ClubID {
		if !usecase.Rights(ctx).Admin {
			return usecase.ErrGameForbidden
		}
		var owner bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM active_clubs WHERE workspace=$1 AND id=$2 AND owner_id=$3)", w, current, p.ID).Scan(&owner); err != nil {
			return err
		}
		if owner {
			return usecase.ErrClubOwner
		}
	}
	var available bool
	err = tx.QueryRow(ctx, `WITH target AS (
 SELECT id, ($7::boolean OR alias=$2 OR alias_available_at IS NULL OR alias_available_at<=now()) AS allowed
 FROM players WHERE merged_into IS NULL AND workspace=$1 AND id=$6 FOR UPDATE
 ), saved AS (
 UPDATE players AS item SET alias=$2,name=$3,city=$4,club_judge=(club_judge AND club_id IS NOT DISTINCT FROM nullif($5,'')),club_id=nullif($5,''),
 appearance=coalesce($8::jsonb,item.appearance),
 alias_available_at=CASE WHEN alias=$2 OR $7 THEN alias_available_at ELSE now()+interval '1 month' END
 FROM target WHERE item.id=target.id AND target.allowed RETURNING item.id
 )
 SELECT allowed FROM target`, w, p.Alias, p.Name, p.City, p.ClubID, p.ID, p.AdminOverride, p.Appearance).Scan(&available)
	if err != nil {
		return directoryError(err)
	}
	if !available {
		return usecase.ErrAliasCooldown
	}
	return tx.Commit(ctx)
}
func (d *Database) FindPlayer(ctx context.Context, w, id string) (usecase.Profile, error) {
	var p usecase.Profile
	err := d.pool.QueryRow(ctx, "SELECT id,alias,name FROM players WHERE merged_into IS NULL AND workspace=$1 AND id=$2", w, id).Scan(&p.ID, &p.Alias, &p.Name)
	return p, directoryError(err)
}
