package repository

import (
	"context"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (d *Database) Permissions(ctx context.Context, w string, u usecase.Identity) (usecase.Permissions, error) {
	p := usecase.Permissions{Identity: u, ClubJudge: map[string]bool{}, Organizer: map[string]bool{}, Clubs: map[string]bool{}, Manage: map[string]bool{}, Judge: map[string]bool{}, Operator: map[string]bool{}, Images: map[string]string{}, Entries: []usecase.Change{}, Registered: []string{}}
	rows, err := d.pool.Query(ctx, `SELECT 'club',id,'' FROM clubs WHERE workspace=$1 AND (owner_id=$2 OR $3)
 UNION ALL SELECT e.kind,e.id,e.club_id FROM events e JOIN clubs c ON c.id=e.club_id WHERE e.workspace=$1 AND (c.owner_id=$2 OR $3)
 UNION ALL SELECT 'club_judge',club_id,'' FROM players WHERE workspace=$1 AND id=$2 AND club_judge AND club_id IS NOT NULL
 UNION ALL SELECT 'judge',e.id,'' FROM events e JOIN players p ON p.club_id=e.club_id AND p.workspace=e.workspace WHERE e.workspace=$1 AND e.kind='ratings' AND p.id=$2 AND p.club_judge
 UNION ALL SELECT s.role,s.event_id,'' FROM event_staff s JOIN events e ON e.id=s.event_id WHERE e.workspace=$1 AND s.player_id=$2
 UNION ALL SELECT 'image',scope||':'||target,version FROM media WHERE workspace=$1`, w, u.ID, u.Admin)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, id, detail string
		if err = rows.Scan(&kind, &id, &detail); err != nil {
			return p, err
		}
		switch kind {
		case "club_judge":
			p.ClubJudge[id] = true
		case "organizer":
			p.Organizer[id] = true
		case "club":
			p.Clubs[id] = true
		case "tournaments":
			p.Manage[id] = true
		case "ratings":
			p.Manage[id] = true
			p.Judge[id] = true
		case "judge":
			p.Judge[id] = true
		case "operator":
			p.Operator[id] = true
		case "image":
			p.Images[id] = detail
		}
	}
	if rows.Err() != nil || u.ID == "" {
		return p, rows.Err()
	}
	rows, err = d.pool.Query(ctx, `SELECT scope,target,player_id,status,'' FROM applications WHERE workspace=$1
 UNION ALL SELECT 'club',club_id,id,'assigned','judge' FROM players WHERE workspace=$1 AND club_id IS NOT NULL AND club_judge
 UNION ALL SELECT CASE e.kind WHEN 'ratings' THEN 'rating' ELSE 'tournament' END,s.event_id,s.player_id,'assigned',s.role FROM event_staff s JOIN events e ON e.id=s.event_id WHERE e.workspace=$1
 UNION ALL SELECT 'registered','',player_id,'','' FROM accounts WHERE workspace=$1`, w)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var c usecase.Change
		if err = rows.Scan(&c.Scope, &c.Target, &c.Player, &c.Action, &c.Role); err != nil {
			return p, err
		}
		if c.Scope == "registered" {
			if len(p.Clubs) > 0 || len(p.Organizer) > 0 {
				p.Registered = append(p.Registered, c.Player)
			}
			continue
		}
		if c.Player == u.ID || c.Scope == "club" && p.Clubs[c.Target] || c.Scope == "rating" && p.Manage[c.Target] || c.Scope == "tournament" && p.CanOrganize(c.Target) {
			p.Entries = append(p.Entries, c)
		}
	}
	return p, rows.Err()
}
func (d *Database) ChangeAccess(ctx context.Context, w string, c usecase.Change) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var ok bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE workspace=$1 AND player_id=$2) AND
 CASE WHEN $3='club' THEN EXISTS(SELECT 1 FROM clubs WHERE workspace=$1 AND id=$4 FOR KEY SHARE)
 ELSE EXISTS(SELECT 1 FROM events WHERE workspace=$1 AND kind=$3||'s' AND id=$4 FOR KEY SHARE) END`, w, c.Player, c.Scope, c.Target).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return usecase.ErrEntry
	}
	if c.Scope == "club" && (c.Action == "grant" || c.Action == "revoke") {
		res, err := tx.Exec(ctx, "UPDATE players SET club_judge=$4 WHERE workspace=$1 AND id=$2 AND club_id=$3", w, c.Player, c.Target, c.Action == "grant")
		if err != nil {
			return err
		}
		if res.RowsAffected() != 1 {
			return usecase.ErrEntry
		}
		return tx.Commit(ctx)
	}
	switch c.Action {
	case "grant":
		_, err = tx.Exec(ctx, "INSERT INTO event_staff VALUES($1,$2,$3) ON CONFLICT DO NOTHING", c.Target, c.Player, c.Role)
	case "revoke":
		_, err = tx.Exec(ctx, "DELETE FROM event_staff WHERE event_id=$1 AND player_id=$2 AND role=$3", c.Target, c.Player, c.Role)
		if err == nil && c.Role == "operator" {
			_, err = tx.Exec(ctx, "DELETE FROM channels WHERE event_id=$1", c.Target)
		}
	case "apply":
		_, err = tx.Exec(ctx, `INSERT INTO applications VALUES($1,$2,$3,$4,'pending') ON CONFLICT(workspace,scope,target,player_id) DO UPDATE SET status='pending' WHERE applications.status='rejected'`, w, c.Scope, c.Target, c.Player)
	case "accept", "reject":
		status := "rejected"
		if c.Action == "accept" {
			status = "accepted"
		}
		res, e := tx.Exec(ctx, `UPDATE applications SET status=$5 WHERE workspace=$1 AND scope=$2 AND target=$3 AND player_id=$4 AND status='pending'`, w, c.Scope, c.Target, c.Player, status)
		if e != nil {
			return e
		}
		if res.RowsAffected() != 1 {
			return usecase.ErrEntry
		}
		if c.Scope == "club" && c.Action == "accept" {
			res, e = tx.Exec(ctx, "UPDATE players SET club_id=$1 WHERE id=$2 AND workspace=$3 AND club_id IS NULL", c.Target, c.Player, w)
			if e != nil {
				return e
			}
			if res.RowsAffected() != 1 {
				return usecase.ErrEntry
			}
			_, err = tx.Exec(ctx, "UPDATE applications SET status='rejected' WHERE player_id=$1 AND scope='club' AND status='pending'", c.Player)
		}
	default:
		return usecase.ErrEntry
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
