package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) SaveClub(ctx context.Context, q *v.SaveClubRequest) (*v.SaveClubResponse, error) {
	alias, err := s.games.SaveClub(ctx, s.actor, s.club, usecase.Club{ID: q.Id, AdminOverride: q.AdminOverride, Name: q.Name, Alias: q.Alias, City: q.City, Description: q.Description, Address: q.Address, Telegram: q.Telegram, VK: q.Vk, Logo: q.Logo})
	if err != nil {
		return nil, apiError(err)
	}
	return &v.SaveClubResponse{Alias: alias}, nil
}
