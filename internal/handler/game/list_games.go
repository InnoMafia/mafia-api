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
		game := &gamev1.GameSummary{Revision: int32(record.Revision), Excluded: record.State.Excluded, Id: record.ID, EventId: record.State.EventID, Round: int32(record.State.Round), Table: int32(record.State.Table), Number: int32(record.Number)}
		if record.State.Outcome != nil {
			game.Outcome = *record.State.Outcome
			for i, player := range record.State.Players {
				if strings.TrimSpace(player.Name) == "" {
					continue
				}
				score := record.State.Score(player)
				game.Players = append(game.Players, &gamev1.PlayerResult{
					Place: int32(i + 1), Name: player.Name, PlayerId: player.ProfileID, Alias: player.Alias, Role: player.Role,
					Bonus: score.Bonus, TotalPoints: score.Total(),
					Details: &gamev1.ScoreDetails{
						Victory: score.Victory, BestMove: score.BestMove,
						Penalty: score.Penalty, Technical: score.Technical,
					},
				})
			}
		}
		result.Games = append(result.Games, game)
	}
	return result, nil
}
