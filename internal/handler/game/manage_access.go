package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"time"
)

func (s *Service) ManageAccess(ctx context.Context, q *v.ManageAccessRequest) (*v.ManageAccessResponse, error) {
	switch q.Action {
	case "assign", "unassign", "saveTemplate", "dropTemplate", "clubLog":
		g := usecase.Grant{Scope: q.Scope, Target: q.Target, Label: q.Role, Player: q.PlayerId, Permissions: q.Permissions, UntilFinish: q.UntilFinish}
		if q.ExpiresAt != "" {
			deadline, err := time.Parse(time.RFC3339, q.ExpiresAt)
			if err != nil {
				return nil, apiError(usecase.ErrEntry)
			}
			g.ExpiresAt = &deadline
		}
		out, err := s.access.Configure(ctx, q.Action, g)
		if err != nil {
			return nil, apiError(err)
		}
		data, err := dataMessage(out)
		return &v.ManageAccessResponse{Data: data}, err
	}
	err := s.access.Change(ctx, usecase.Change{Scope: q.Scope, Target: q.Target, Action: q.Action, Player: q.PlayerId, Role: q.Role})
	if err != nil {
		return nil, apiError(err)
	}
	return &v.ManageAccessResponse{}, nil
}
