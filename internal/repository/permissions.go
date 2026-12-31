package repository

import (
	"context"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"strconv"
)

func (d *Database) Permissions(ctx context.Context, w string, u usecase.Identity) (usecase.Permissions, error) {
	return permissions(ctx, d.pool, w, u, accountView)
}

// RequestRights skips UI-only metadata and grants for other users on the game command path.
func (d *Database) RequestRights(ctx context.Context, w string, u usecase.Identity) (usecase.Permissions, error) {
	return permissions(ctx, d.pool, w, u, requestView)
}

type permissionView int

const (
	requestView    permissionView = iota
	delegationView                // Review existing grants in the same transaction before replacing them.
	accountView
)

func permissions(ctx context.Context, db querier, w string, u usecase.Identity, view permissionView) (usecase.Permissions, error) {
	children := map[string]map[string]string{}
	p := usecase.Permissions{Extra: map[string][]string{}, Grants: []usecase.Grant{}, Identity: u, Referee: map[string]int{}, AliasAvailable: map[string]string{}, ClubJudge: map[string]bool{}, Organizer: map[string]bool{}, Clubs: map[string]bool{}, Manage: map[string]bool{}, Judge: map[string]bool{}, Operator: map[string]bool{}, Images: map[string]string{}, Entries: []usecase.Change{}, Registered: []string{}}
	rows, err := db.Query(ctx, `SELECT 'club',id,'' FROM active_clubs WHERE workspace=$1 AND (owner_id=$2 OR $3)
 UNION ALL SELECT e.kind,e.id,e.club_id FROM active_events e JOIN active_clubs c ON c.id=e.club_id WHERE e.workspace=$1 AND (c.owner_id=$2 OR $3)
 UNION ALL SELECT 'child_'||e.kind,e.id,e.club_id FROM active_events e WHERE e.workspace=$1 AND e.club_id IN(SELECT target FROM delegations WHERE workspace=$1 AND scope='club' AND player_id=$2)
 UNION ALL SELECT 'club_judge',club_id,'' FROM players WHERE workspace=$1 AND id=$2 AND club_judge AND club_id IS NOT NULL
 UNION ALL SELECT 'judge',e.id,'' FROM active_events e JOIN players p ON p.club_id=e.club_id AND p.workspace=e.workspace WHERE e.workspace=$1 AND e.kind='ratings' AND p.id=$2 AND p.club_judge
 UNION ALL SELECT s.role,s.event_id,'' FROM event_staff s JOIN active_events e ON e.id=s.event_id WHERE e.workspace=$1 AND s.player_id=$2 AND (s.role<>'operator' OR e.kind='tournaments')
 UNION ALL SELECT 'referee',id,tournament->'Judges'->>$2 FROM active_events WHERE workspace=$1 AND tournament->'Judges' ? $2
 UNION ALL SELECT 'cooldown',id,to_char(alias_available_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') FROM players WHERE $4 AND workspace=$1 AND id=$2 AND alias_available_at>now()
 UNION ALL SELECT 'cooldown',id,to_char(alias_available_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') FROM active_clubs WHERE $4 AND workspace=$1 AND owner_id=$2 AND alias_available_at>now()
 UNION ALL SELECT 'frame',id,appearance->>'frame' FROM players WHERE $4 AND workspace=$1 AND id=$2 AND appearance->>'frame' IS NOT NULL
 UNION ALL SELECT 'image',scope||':'||target,version FROM media WHERE $4 AND workspace=$1`, w, u.ID, u.Admin, view == accountView)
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
		case "child_ratings", "child_tournaments":
			if children[detail] == nil {
				children[detail] = map[string]string{}
			}
			children[detail][id] = kind[6 : len(kind)-1]
		case "club_judge":
			p.ClubJudge[id] = true
		case "referee":
			p.Referee[id], _ = strconv.Atoi(detail)
		case "organizer":
			p.Judge[id] = true
			p.Organizer[id] = true
		case "club":
			p.Clubs[id] = true
		case "tournaments", "ratings":
			if kind == "tournaments" {
				p.Operator[id] = true
			}
			p.Manage[id] = true
			p.Judge[id] = true
		case "judge":
			p.Judge[id] = true
		case "operator":
			p.Operator[id] = true
		case "cooldown":
			p.AliasAvailable[id] = detail
		case "frame":
			p.AvatarFrame = detail
		case "image":
			p.Images[id] = detail
		}
	}
	if view == accountView && rows.Err() == nil {
		p.Shop, err = readCatalog(ctx, db, w)
		if err != nil {
			return p, err
		}
	}
	if rows.Err() != nil || u.ID == "" {
		return p, rows.Err()
	}
	if err = loadGrants(ctx, db, w, &p, children, view); err != nil {
		return p, err
	}
	if view != accountView {
		return p, nil
	}
	includeRegistered := len(p.Extra) > 0 || u.Admin || len(p.Clubs) > 0 || len(p.Organizer) > 0 || len(p.Judge) > 0
	rows, err = db.Query(ctx, `SELECT scope,target,player_id,status,'' FROM applications WHERE workspace=$1 AND scope='club' AND target IN (SELECT id FROM active_clubs)
 UNION ALL SELECT 'club',club_id,id,'assigned','judge' FROM players WHERE workspace=$1 AND club_id IS NOT NULL AND club_judge
 UNION ALL SELECT CASE e.kind WHEN 'ratings' THEN 'rating' ELSE 'tournament' END,s.event_id,s.player_id,'assigned',s.role FROM event_staff s JOIN active_events e ON e.id=s.event_id WHERE e.workspace=$1 AND (s.role<>'operator' OR e.kind='tournaments')
 UNION ALL SELECT 'registered','',player_id,'','' FROM accounts a WHERE $2 AND workspace=$1 AND NOT a.blocked AND EXISTS(SELECT FROM players p WHERE p.id=a.player_id AND p.merged_into IS NULL)`, w, includeRegistered)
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
			p.Registered = append(p.Registered, c.Player)
			continue
		}
		if c.Player == u.ID || c.Role != "" && p.CanDelegate(c.Scope, c.Target) || (c.Scope == "club" && p.CanReviewClub(c.Target)) || (c.Scope == "tournament" && (p.CanOrganize(c.Target) || p.Judge[c.Target])) || (c.Scope == "rating" && (p.Manage[c.Target] || p.Judge[c.Target])) {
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
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM accounts a JOIN players p ON p.id=a.player_id WHERE a.workspace=$1 AND a.player_id=$2 AND p.merged_into IS NULL) AND
 CASE WHEN $3='club' THEN EXISTS(SELECT 1 FROM active_clubs WHERE workspace=$1 AND id=$4 FOR KEY SHARE)
 ELSE EXISTS(SELECT 1 FROM active_events WHERE workspace=$1 AND kind=$3||'s' AND id=$4 FOR KEY SHARE) END`, w, c.Player, c.Scope, c.Target).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return usecase.ErrEntry
	}
	if c.Action == "grant" || c.Action == "revoke" {
		var owner bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM active_clubs c WHERE c.workspace=$1 AND c.owner_id=$2 AND
 (($3='club' AND c.id=$4) OR ($3<>'club' AND c.id=(SELECT club_id FROM active_events WHERE id=$4))) FOR SHARE)`, w, c.Player, c.Scope, c.Target).Scan(&owner)
		if err != nil {
			return err
		}
		if owner {
			return usecase.ErrGameForbidden
		}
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
	case "withdraw":
		_, err = tx.Exec(ctx, `DELETE FROM applications WHERE workspace=$1 AND scope=$2 AND target=$3 AND player_id=$4 AND status='pending'`, w, c.Scope, c.Target, c.Player)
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
