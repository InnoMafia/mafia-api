package repository

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
)

func (d *Database) WithTournament(ctx context.Context, w, id string, write bool, fn func(*usecase.Schedule) error) error {
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	lock := ""
	if write {
		lock = " FOR UPDATE"
	}
	s := usecase.Schedule{EventID: id, Changed: map[string]bool{}, Removed: map[string]bool{}, Profiles: map[string]usecase.Profile{}, Accounts: map[string]bool{}}
	err = tx.QueryRow(ctx, "SELECT tournament,ci_enabled FROM active_events WHERE workspace=$1 AND id=$2 AND kind='tournaments'"+lock, w, id).Scan(&s.Tournament, &s.Settings.CiEnabled)
	if err != nil {
		return directoryError(err)
	}
	rows, err := tx.Query(ctx, "SELECT id,number,revision,state,event_id,created_at FROM active_games WHERE club_id=$1 AND event_id=$2 ORDER BY number"+lock, w, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		g, e := scanGame(rows)
		if e != nil {
			rows.Close()
			return e
		}
		s.Games = append(s.Games, g)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if write {
		rows, err = tx.Query(ctx, "SELECT p.id,p.name,p.alias,EXISTS(SELECT FROM accounts a WHERE a.player_id=p.id AND a.workspace=$1) FROM players p WHERE p.workspace=$1 AND merged_into IS NULL", w)
		if err != nil {
			return err
		}
		for rows.Next() {
			var p usecase.Profile
			var account bool
			if err = rows.Scan(&p.ID, &p.Name, &p.Alias, &account); err != nil {
				rows.Close()
				return err
			}
			s.Profiles[p.ID] = p
			s.Accounts[p.ID] = account
		}
		if err = rows.Err(); err != nil {
			return err
		}
	}
	if err = fn(&s); err != nil {
		return err
	}
	if !write {
		return nil
	}
	rounds := 0
	roster := []string{}
	for i := range s.Games {
		g := &s.Games[i]
		switch {
		case s.Removed[g.ID]:
			_, err = tx.Exec(ctx, "UPDATE games SET deleted_at=now() WHERE id=$1", g.ID)
		case g.ID == "":
			*g, err = insertGame(ctx, tx, w, g.State)
		case s.Changed[g.ID]:
			_, err = tx.Exec(ctx, "UPDATE games SET state=$2,revision=revision+1 WHERE id=$1", g.ID, g.State)
		}
		if err != nil {
			return err
		}
		if !s.Removed[g.ID] {
			rounds = max(rounds, g.State.Round)
		}
	}
	for _, m := range s.Members {
		if m.Confirmed && !m.DQ {
			roster = append(roster, m.ID)
		}
	}
	raw, err := json.Marshal(s.Tournament)
	if err != nil {
		return err
	}
	// Keep a single source of truth for both types of event.
	_, err = tx.Exec(ctx, "UPDATE events SET tournament=($2::jsonb #- '{Settings,CiEnabled}'),rounds=$3,roster=$4,name=coalesce($5,name),ci_enabled=$6 WHERE id=$1", id, raw, rounds, roster, s.NewName, s.Settings.CiEnabled)
	if err != nil {
		return err
	}
	if s.NewLogo != nil {
		_, err = tx.Exec(ctx, `INSERT INTO media(workspace,scope,target,version,content) VALUES($1,'tournament',$2,$3,$4)
 ON CONFLICT(workspace,scope,target) DO UPDATE SET version=excluded.version,content=excluded.content`, w, id, rand.Text(), s.NewLogo)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
