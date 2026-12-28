package usecase

import (
	"context"
	"slices"
	"strings"
	"time"
)

// Grants are additive across scopes. Site privileges never imply local ownership.
type Grant struct {
	Scope       string     `json:"scope"`
	Target      string     `json:"target"`
	Player      string     `json:"playerId"`
	Label       string     `json:"label"`
	Permissions []string   `json:"permissions"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	UntilFinish bool       `json:"untilFinish"`
}

var validGrants = map[string][]string{
	"site":       strings.Fields("users profiles merge restore transfer games annul log"),
	"club":       strings.Fields("review remove staff settings log play own edit annul broadcast rating.create rating.settings rating.finish rating.delete tournament.create tournament.settings tournament.finish tournament.delete members stages generate seat officials publish"),
	"rating":     strings.Fields("play own edit annul broadcast settings finish delete staff"),
	"tournament": strings.Fields("play own edit annul broadcast settings finish delete staff members stages generate seat officials publish"),
}

func (p Permissions) Has(id, key string) bool { return slices.Contains(p.Extra[id], key) }
func (p Permissions) Site(key string) bool    { return p.Admin || p.Has("site", key) }
func (p Permissions) Club(id, key string) bool {
	return p.Clubs[id] || p.Has(id, key) || p.ClubJudge[id] && (key == "review" || key == "rating.create")
}
func (p Permissions) Event(id, key string) bool {
	if key == "annul" {
		return p.Manage[id] || p.Has(id, key)
	}
	if p.CanOrganize(id) && key != "broadcast" {
		return true
	}
	if p.Has(id, key) {
		return true
	}
	switch key {
	case "play", "own", "edit", "members", "stages", "generate", "seat", "officials", "finish":
		return p.Judge[id]
	case "broadcast":
		return p.Manage[id] || p.Operator[id]
	}
	return false
}
func (p Permissions) GameAllowed(event string, table int, finished bool, judge string) bool {
	if p.ID == "" {
		return false
	}
	if p.Admin {
		return true
	}
	if !finished {
		return p.Event(event, "play") || table > 0 && p.Referee[event] == table
	}
	return p.Event(event, "edit") || judge == p.ID && p.Event(event, "own")
}
func (p Permissions) CanDelegate(scope, target string) bool {
	switch scope {
	case "site":
		return target == "site" && p.Admin
	case "club":
		return p.Club(target, "staff")
	case "rating", "tournament":
		return p.Event(target, "staff")
	}
	return false
}
func (p Permissions) CanGrant(g Grant) bool {
	if !p.CanDelegate(g.Scope, g.Target) || g.Player == p.ID {
		return false
	}
	if p.Admin || p.Clubs[g.Target] || p.Manage[g.Target] {
		return true
	}
	for _, key := range g.Permissions {
		if g.Scope == "club" && !p.Club(g.Target, key) || g.Scope != "club" && !p.Event(g.Target, key) {
			return false
		}
	}
	return true
}
func (p *Permissions) AddGrant(g Grant, events map[string]string) {
	p.Extra[g.Target] = append(p.Extra[g.Target], g.Permissions...)
	if g.Scope == "club" {
		for id, kind := range events {
			for _, key := range g.Permissions {
				dest := strings.TrimPrefix(key, kind+".")
				if !slices.Contains([]string{"settings", "finish", "delete"}, key) && slices.Contains(validGrants[kind], dest) {
					p.Extra[id] = append(p.Extra[id], dest)
				}
			}
		}
	}
}
func (a *Access) Configure(ctx context.Context, action string, g Grant) (map[string]any, error) {
	p := Rights(ctx)
	if p.ID == "" || g.Target == "" || validGrants[g.Scope] == nil {
		return nil, ErrGameForbidden
	}
	if action == "clubLog" {
		if g.Scope != "club" || !p.Club(g.Target, "log") {
			return nil, ErrGameForbidden
		}
	} else {
		template := action == "saveTemplate" || action == "dropTemplate"
		if !template && action != "assign" && action != "unassign" {
			return nil, ErrEntry
		}
		g.Label = strings.TrimSpace(g.Label)
		if template {
			g.Player = ""
			g.UntilFinish = false
			g.ExpiresAt = nil
		}
		if !template && g.Player == "" || action != "unassign" && !validText(g.Label, 1, 50) || len(g.Permissions) > len(validGrants[g.Scope]) {
			return nil, ErrEntry
		}
		if g.UntilFinish && (g.Scope == "club" || g.Scope == "site" || g.ExpiresAt != nil) || g.ExpiresAt != nil && !g.ExpiresAt.After(time.Now()) {
			return nil, ErrEntry
		}
		if action == "assign" || action == "saveTemplate" {
			if len(g.Permissions) == 0 {
				return nil, ErrEntry
			}
			for i, key := range g.Permissions {
				if !slices.Contains(validGrants[g.Scope], key) || slices.Contains(g.Permissions[:i], key) {
					return nil, ErrEntry
				}
			}
		}
		if !p.CanGrant(g) {
			return nil, ErrGameForbidden
		}
	}
	return a.db.Configure(ctx, a.workspace, action, g)
}
