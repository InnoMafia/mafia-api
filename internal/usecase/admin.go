package usecase

import (
	"context"
	"errors"
	"net/mail"
	"strings"
)

var ErrReason = errors.New("Укажите причину от 3 до 300 символов")

func (p Permissions) AllowsAdmin(action string) bool {
	if p.Admin {
		return true
	}
	switch action {
	case "list":
		return len(p.Extra["site"]) > 0
	case "include", "exclude":
		return true // grant checked on the specific game inside the transaction
	case "log":
		return p.Site("log")
	case "block", "unblock":
		return p.Site("users")
	case "restoreClub", "restoreEvent", "restoreGame":
		return p.Site("restore")
	case "transfer", "merge":
		return p.Site(action)
	case "result", "trashGame":
		return p.Site("games")
	}
	return false
}

var ErrMergeConflict = errors.New("Профили совпадают за одним столом или в рассадке. Сначала устраните совпадение.")
var ErrAdminConflict = errors.New("Проверьте выбранные записи и права. Обновите страницу и повторите действие.")

type AdminCommand struct {
	Action, Target, Value, Reason string
	Revision                      int
	Before                        int64
	ShopChange
}

func (a *Access) Admin(ctx context.Context, c AdminCommand) (map[string]any, error) {
	u := Rights(ctx)
	c.Reason = strings.TrimSpace(c.Reason)
	if u.ID == "" || !u.AllowsAdmin(c.Action) {
		return nil, ErrGameForbidden
	}
	if c.Action != "list" && c.Action != "log" && c.Target == "" {
		return nil, ErrEntry
	}
	switch c.Action {
	case "createItem", "configureItem", "deleteItem", "restoreItem", "wallets", "adjustWallet", "walletHistory":
		if err := c.validateShop(); err != nil {
			return nil, err
		}
	case "block", "demote", "promote", "merge":
		if c.Target == u.ID {
			return nil, ErrAdminConflict
		}
	case "email":
		c.Value = strings.ToLower(strings.TrimSpace(c.Value))
		addr, err := mail.ParseAddress(c.Value)
		if err != nil || addr.Address != c.Value || len(c.Value) > 254 {
			return nil, ErrEntry
		}
	case "restoreClub":
		if c.Value != "" {
			c.Value = normalize(c.Value)
			if !aliasPattern.MatchString(c.Value) {
				return nil, ErrEntry
			}
		}
	case "result":
		if c.Value != "civilian" && c.Value != "mafia" && c.Value != "draw" && c.Value != "" {
			return nil, ErrEntry
		}
	case "include", "exclude":
		if !validText(c.Reason, 3, 300) {
			return nil, ErrReason
		}
	case "verifyElo", "revokeElo", "list", "log", "unblock", "transfer", "restoreEvent", "restoreGame", "trashGame":
	default:
		return nil, ErrEntry
	}
	return a.db.Admin(ctx, a.workspace, c)
}
