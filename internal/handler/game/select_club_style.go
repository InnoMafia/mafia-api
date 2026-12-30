package game

import (
	"context"

	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) SelectClubStyle(ctx context.Context, q *v.SelectClubStyleRequest) (*v.SelectClubStyleResponse, error) {
	err := s.games.SelectClubStyle(ctx, s.actor, s.club, q.Id, usecase.StyleSelection{Key: q.Style, ConfirmedPrice: int(q.ConfirmedPrice)})
	if err != nil {
		return nil, apiError(err)
	}
	return &v.SelectClubStyleResponse{}, nil
}
