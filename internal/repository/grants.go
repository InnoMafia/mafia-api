package repository

import (
	"context"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
	"slices"
)

type querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func loadGrants(ctx context.Context, db querier, w string, p *usecase.Permissions, children map[string]map[string]string, view permissionView) error {
	rows, err := db.Query(ctx, `SELECT g.scope,g.target,g.player_id,g.label,g.permissions,g.expires_at,g.until_finish
 FROM delegations g JOIN players m ON m.workspace=g.workspace AND m.id=g.player_id
 WHERE g.workspace=$1 AND ($2 OR g.player_id=$3) AND m.merged_into IS NULL AND (g.expires_at IS NULL OR g.expires_at>now())
 AND (g.scope='site' OR (g.scope='club' AND m.club_id=g.target AND EXISTS(SELECT FROM active_clubs c WHERE c.id=g.target))
 OR (g.scope IN ('rating','tournament') AND EXISTS(SELECT FROM active_events e WHERE e.id=g.target AND e.workspace=$1)))
 UNION ALL SELECT scope,target,'',label,permissions,NULL,false FROM role_templates WHERE $4 AND workspace=$1 ORDER BY 4`, w, view != requestView, p.ID, view == accountView)
	if err != nil {
		return err
	}
	defer rows.Close()
	var grants []usecase.Grant
	for rows.Next() {
		var g usecase.Grant
		if err = rows.Scan(&g.Scope, &g.Target, &g.Player, &g.Label, &g.Permissions, &g.ExpiresAt, &g.UntilFinish); err != nil {
			return err
		}
		// Ignore obsolete rating operators, retaining other rights on mixed grants.
		if g.Scope == "rating" {
			g.Permissions = slices.DeleteFunc(g.Permissions, func(key string) bool { return key == "broadcast" })
			if len(g.Permissions) == 0 {
				continue
			}
		}
		if g.Player == p.ID {
			p.AddGrant(g, children[g.Target])
		}
		if view != requestView {
			grants = append(grants, g)
		}
	}
	for _, g := range grants {
		if g.Player == p.ID || p.CanDelegate(g.Scope, g.Target) {
			p.Grants = append(p.Grants, g)
		}
	}
	return rows.Err()
}

const localActivity = `SELECT jsonb_build_object('log',coalesce(jsonb_agg(to_jsonb(t) ORDER BY id DESC),'[]')) FROM (
 SELECT id,actor,entity,target,operation,happened,coalesce(current_value->>'label',previous->>'label','') label,
 coalesce(current_value->>'player_id',previous->>'player_id','') player,
 CASE WHEN entity='games' AND current_value ? 'excluded' AND operation='UPDATE'
 THEN CASE WHEN current_value->>'excluded'='true' THEN 'excluded' ELSE 'included' END
 ELSE coalesce(current_value->>'status','') END status,
 CASE WHEN entity='games' THEN (SELECT concat('№ ',g.number,' · ',coalesce(g.event_name,e.name)) FROM games g JOIN events e ON g.event_id=e.id WHERE g.id=activity_log.target AND g.club_id=$1) END game, coalesce(current_value->>'annul_reason','') reason
 FROM activity_log WHERE workspace=$1 AND club_ref=$2 ORDER BY id DESC LIMIT 100) t`

func (d *Database) Configure(ctx context.Context, w, action string, g usecase.Grant) (map[string]any, error) {
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	result := map[string]any{}
	var actor usecase.Identity
	actor.ID = usecase.Rights(ctx).ID
	if err = tx.QueryRow(ctx, `SELECT admin FROM accounts WHERE workspace=$1 AND player_id=$2 AND NOT blocked FOR SHARE`, w, actor.ID).Scan(&actor.Admin); err != nil {
		return nil, usecase.ErrGameForbidden
	}
	p, err := permissions(ctx, tx, w, actor, delegationView)
	if err != nil {
		return nil, err
	}
	if action == "clubLog" {
		if !p.Club(g.Target, "log") {
			return nil, usecase.ErrGameForbidden
		}
		err = tx.QueryRow(ctx, localActivity, w, g.Target).Scan(&result)
		return result, err
	}
	if !p.CanGrant(g) {
		return nil, usecase.ErrGameForbidden
	}
	var owner string
	var closed bool
	switch g.Scope {
	case "site":
		if g.Target != "site" || !actor.Admin {
			return nil, usecase.ErrGameForbidden
		}
	case "club":
		err = tx.QueryRow(ctx, "SELECT coalesce(owner_id,'') FROM active_clubs WHERE workspace=$1 AND id=$2 FOR UPDATE", w, g.Target).Scan(&owner)
	default:
		err = tx.QueryRow(ctx, `SELECT coalesce(c.owner_id,''),e.rating_closed OR coalesce(e.tournament->>'Closed','false')='true'
    FROM active_events e JOIN active_clubs c ON c.id=e.club_id WHERE e.workspace=$1 AND e.id=$2 AND e.kind=$3||'s' FOR UPDATE`, w, g.Target, g.Scope).Scan(&owner, &closed)
	}
	if err != nil {
		return nil, directoryError(err)
	}
	if closed && g.UntilFinish {
		return nil, usecase.ErrEntry
	}
	for _, old := range p.Grants {
		// Limited staff may not turn a temporary delegation into permanent access.
		if old.Player == actor.ID && !actor.Admin && owner != actor.ID && (old.Target == g.Target || old.Scope == "club" && p.Has(g.Target, "staff")) && action == "assign" {
			if old.ExpiresAt != nil && (g.ExpiresAt == nil || g.ExpiresAt.After(*old.ExpiresAt)) || old.UntilFinish && !g.UntilFinish {
				return nil, usecase.ErrGameForbidden
			}
		}
		if old.Target == g.Target && old.Scope == g.Scope && old.Player == g.Player && (g.Player != "" || old.Label == g.Label) && !p.CanGrant(old) {
			return nil, usecase.ErrGameForbidden
		}
	}
	if action == "saveTemplate" {
		_, err = tx.Exec(ctx, `INSERT INTO role_templates(workspace,scope,target,label,permissions) VALUES($1,$2,$3,$4,$5)
   ON CONFLICT(workspace,scope,target,label) DO UPDATE SET permissions=excluded.permissions`, w, g.Scope, g.Target, g.Label, g.Permissions)
	} else if action == "dropTemplate" {
		err = changed(tx.Exec(ctx, "DELETE FROM role_templates WHERE workspace=$1 AND scope=$2 AND target=$3 AND label=$4", w, g.Scope, g.Target, g.Label))
	} else {
		if owner == g.Player || actor.ID == g.Player {
			return nil, usecase.ErrGameForbidden
		}
		var admin, legacy, blocked bool
		var club string
		err = tx.QueryRow(ctx, `SELECT a.admin, p.club_judge, a.blocked, coalesce(p.club_id,'')
   FROM accounts a JOIN players p ON p.id=a.player_id WHERE a.workspace=$1 AND p.id=$2 AND p.merged_into IS NULL FOR UPDATE`, w, g.Player).Scan(&admin, &legacy, &blocked, &club)
		if err != nil {
			return nil, directoryError(err)
		}
		if g.Scope == "site" && admin || blocked && action == "assign" || g.Scope == "club" && club != g.Target {
			return nil, usecase.ErrGameForbidden
		}
		// Replace, rather than stack, direct legacy roles when the owner edits them.
		if g.Scope == "club" && legacy {
			if !p.Clubs[g.Target] {
				return nil, usecase.ErrGameForbidden
			}
			_, err = tx.Exec(ctx, "UPDATE players SET club_judge=false WHERE workspace=$1 AND id=$2", w, g.Player)
		} else if g.Scope == "rating" || g.Scope == "tournament" {
			var tagCount int
			if err = tx.QueryRow(ctx, "SELECT count(*) FROM event_staff WHERE event_id=$1 AND player_id=$2", g.Target, g.Player).Scan(&tagCount); err != nil {
				return nil, err
			}
			if tagCount > 0 && !p.Manage[g.Target] {
				return nil, usecase.ErrGameForbidden
			}
			_, err = tx.Exec(ctx, "DELETE FROM event_staff WHERE event_id=$1 AND player_id=$2", g.Target, g.Player)
		}
		if err != nil {
			return nil, err
		}
		if action == "assign" {
			_, err = tx.Exec(ctx, `INSERT INTO delegations(workspace,scope,target,player_id,label,permissions,expires_at,until_finish)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(workspace,scope,target,player_id)
    DO UPDATE SET label=excluded.label,permissions=excluded.permissions,expires_at=excluded.expires_at,until_finish=excluded.until_finish`, w, g.Scope, g.Target, g.Player, g.Label, g.Permissions, g.ExpiresAt, g.UntilFinish)
		} else {
			_, err = tx.Exec(ctx, "DELETE FROM delegations WHERE workspace=$1 AND scope=$2 AND target=$3 AND player_id=$4", w, g.Scope, g.Target, g.Player)
		}
	}
	if err != nil {
		return nil, directoryError(err)
	}
	return result, tx.Commit(ctx)
}
