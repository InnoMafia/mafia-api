package game

import (
	"context"

	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) SelectProfileItem(ctx context.Context, q *v.SelectProfileItemRequest) (*v.SelectProfileItemResponse, error) {
	_, err := s.games.PlayerShop(ctx, s.actor, s.club, &usecase.ProfileSelection{Category: q.Category, Key: q.Key, ConfirmedPrice: int(q.ConfirmedPrice)})
	if err != nil {
		return nil, apiError(err)
	}
	return &v.SelectProfileItemResponse{}, nil
}
