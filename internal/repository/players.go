package repository

import (
	"context"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (d *Database) SavePlayer(ctx context.Context, w string, p usecase.Profile) error {
	if p.ID == "" {
		_, err := d.pool.Exec(ctx, "INSERT INTO players(workspace,alias,name,city,club_id) VALUES ($1,$2,$3,$4,nullif($5,''))", w, p.Alias, p.Name, p.City, p.ClubID)
		return directoryError(err)
	}
	var id string
	return directoryError(d.pool.QueryRow(ctx, "UPDATE players SET name=$3,city=$4,club_judge=(club_judge AND club_id IS NOT DISTINCT FROM nullif($5,'')),club_id=nullif($5,'') WHERE workspace=$1 AND alias=$2 AND id=$6 RETURNING id", w, p.Alias, p.Name, p.City, p.ClubID, p.ID).Scan(&id))
}
func (d *Database) FindPlayer(ctx context.Context, w, id string) (usecase.Profile, error) {
	var p usecase.Profile
	err := d.pool.QueryRow(ctx, "SELECT id,alias,name FROM players WHERE workspace=$1 AND id=$2", w, id).Scan(&p.ID, &p.Alias, &p.Name)
	return p, directoryError(err)
}
