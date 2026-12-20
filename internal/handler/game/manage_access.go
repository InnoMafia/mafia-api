package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) ManageAccess(ctx context.Context, q *v.ManageAccessRequest) (*v.ManageAccessResponse, error) {
	err := s.access.Change(ctx, usecase.Change{Scope: q.Scope, Target: q.Target, Action: q.Action, Player: q.PlayerId, Role: q.Role})
	if err != nil {
		return nil, apiError(err)
	}
	return &v.ManageAccessResponse{}, nil
}
