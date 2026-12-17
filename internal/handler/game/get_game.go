package game

import (
	"context"

	gamev1 "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
)

func (s *Service) GetGame(ctx context.Context, request *gamev1.GetGameRequest) (*gamev1.GetGameResponse, error) {
	record, err := s.games.Get(ctx, s.actor, s.club, request.GetId())
	if err != nil {
		return nil, apiError(err)
	}
	game, err := gameMessage(record)
	if err != nil {
		return nil, err
	}
	return &gamev1.GetGameResponse{Game: game}, nil
}
