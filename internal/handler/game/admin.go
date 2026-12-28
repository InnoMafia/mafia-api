package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) Admin(ctx context.Context, q *v.AdminRequest) (*v.AdminResponse, error) {
	result, err := s.access.Admin(ctx, usecase.AdminCommand{Action: q.Action, Reason: q.Reason, Target: q.Target, Value: q.Value, Revision: int(q.Revision), Before: q.Before})
	if err != nil {
		return nil, apiError(err)
	}
	data, err := dataMessage(result)
	return &v.AdminResponse{Data: data}, err
}
