package usecase

import "context"

func (a *Access) SetRatingStatus(ctx context.Context, id, action string) error {
	p := Rights(ctx)
	if p.ID == "" || !p.Event(id, "finish") {
		return ErrGameForbidden
	}
	if action != "finish" && action != "reopen" {
		return ErrEntry
	}
	return a.db.SetRatingClosed(ctx, a.workspace, id, action == "finish")
}
