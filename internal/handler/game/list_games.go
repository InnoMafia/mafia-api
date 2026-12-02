package game

import (
	"context"
	"strings"

	gamev1 "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
)

func (s *Service) ListGames(ctx context.Context, _ *gamev1.ListGamesRequest) (*gamev1.ListGamesResponse, error) {
	records, err := s.games.List(ctx, s.actor, s.club)
	if err != nil {
		return nil, apiError(err)
	}
	result := &gamev1.ListGamesResponse{}
	for _, record := range records {
		game := &gamev1.GameSummary{Id: record.ID, Number: int32(record.Number)}
		if record.State.Outcome != nil {
			game.Outcome = *record.State.Outcome
			for i, player := range record.State.Players {
				if strings.TrimSpace(player.Name) == "" {
					continue
				}
				game.Players = append(game.Players, &gamev1.PlayerResult{
					Place: int32(i + 1), Name: player.Name, Role: player.Role,
					Bonus: player.Bonus, TotalPoints: record.State.TotalPoints(player),
				})
			}
		}
		result.Games = append(result.Games, game)
	}
	return result, nil
}
