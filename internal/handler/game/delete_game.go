package game

import (
	"context"

	gamev1 "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
)

func (s *Service) DeleteGame(ctx context.Context, request *gamev1.DeleteGameRequest) (*gamev1.DeleteGameResponse, error) {
	if err := s.games.Delete(ctx, s.actor, s.club, request.GetId()); err != nil {
		return nil, apiError(err)
	}
	return &gamev1.DeleteGameResponse{}, nil
}
