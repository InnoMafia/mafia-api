package game

import (
	"context"

	gamev1 "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
)

func (s *Service) CreateGame(ctx context.Context, request *gamev1.CreateGameRequest) (*gamev1.CreateGameResponse, error) {
	record, err := s.games.CreateInEvent(ctx, s.actor, s.club, request.GetHideRoles(), request.GetNamedVoting(), request.GetEventId())
	if err != nil {
		return nil, apiError(err)
	}
	game, err := gameMessage(record)
	if err != nil {
		return nil, err
	}
	return &gamev1.CreateGameResponse{Game: game}, nil
}
