package usecase

import (
	"context"
	"errors"
	"net/mail"
	"strings"
)

var ErrMergeConflict = errors.New("Профили совпадают за одним столом или в рассадке. Сначала устраните совпадение.")
var ErrAdminConflict = errors.New("Проверьте выбранные записи и права. Обновите страницу и повторите действие.")

type AdminCommand struct {
	Action, Target, Value string
	Revision              int
	Before                int64
}

func (a *Access) Admin(ctx context.Context, c AdminCommand) (map[string]any, error) {
	u := Rights(ctx)
	if !u.Admin || u.ID == "" {
		return nil, ErrGameForbidden
	}
	if c.Action != "list" && c.Action != "log" && c.Target == "" {
		return nil, ErrEntry
	}
	switch c.Action {
	case "block", "demote", "merge":
		if c.Target == u.ID {
			return nil, ErrAdminConflict
		}
	case "email":
		c.Value = strings.ToLower(strings.TrimSpace(c.Value))
		addr, err := mail.ParseAddress(c.Value)
		if err != nil || addr.Address != c.Value || len(c.Value) > 254 {
			return nil, ErrEntry
		}
	case "result":
		if c.Value != "civilian" && c.Value != "mafia" && c.Value != "draw" && c.Value != "" {
			return nil, ErrEntry
		}
	case "list", "log", "promote", "unblock", "transfer", "restoreClub", "restoreEvent", "restoreGame", "include", "exclude", "trashGame":
	default:
		return nil, ErrEntry
	}
	return a.db.Admin(ctx, a.workspace, c)
}
