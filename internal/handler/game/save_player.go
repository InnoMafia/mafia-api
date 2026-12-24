package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) SavePlayer(ctx context.Context, q *v.SavePlayerRequest) (*v.SavePlayerResponse, error) {
	alias, err := s.games.SavePlayer(ctx, s.actor, s.club, usecase.Profile{ID: q.Id, AdminOverride: q.AdminOverride, Name: q.Name, Alias: q.Alias, City: q.City, ClubID: q.ClubId})
	if err != nil {
		return nil, apiError(err)
	}
	return &v.SavePlayerResponse{Alias: alias}, nil
}
