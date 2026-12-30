package game

import (
	"context"
	"strings"
	"time"

	gamev1 "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) ListGames(ctx context.Context, _ *gamev1.ListGamesRequest) (*gamev1.ListGamesResponse, error) {
	records, err := s.games.List(ctx, s.actor, s.club)
	if err != nil {
		return nil, apiError(err)
	}
	result := &gamev1.ListGamesResponse{}
	p := usecase.Rights(ctx)
	for _, record := range records {
		game := &gamev1.GameSummary{CreatedAt: record.CreatedAt.UTC().Format(time.RFC3339), Revision: int32(record.Revision), Excluded: record.State.Excluded, Id: record.ID, EventId: record.State.EventID, Round: int32(record.State.Round), Table: int32(record.State.Table), Number: int32(record.Number)}
		game.CiEnabled = record.CiEnabled
		game.EloExclusion = record.EloExclusion
		game.Archived, game.EventName, game.ClubName = record.Archived, record.EventName, record.ClubName
		game.CanEdit = !record.Archived && !record.Closed && !record.State.Excluded && p.GameAllowed(record.State.EventID, record.State.Table, record.State.Outcome != nil, record.JudgeID)
		game.CanAnnul = record.State.Outcome != nil && (!record.Closed || record.Archived) && (p.Site("annul") || (!record.Archived && p.Event(record.State.EventID, "annul")))
		if game.CanAnnul {
			game.AnnulReason = record.AnnulReason
		}
		if record.State.Outcome != nil {
			game.Outcome = *record.State.Outcome
			for i, player := range record.State.Players {
				if strings.TrimSpace(player.Name) == "" {
					continue
				}
				score := record.Score(player)
				var elo *gamev1.EloChange
				if i < len(record.Elo) {
					v := record.Elo[i]
					elo = &gamev1.EloChange{After: int32(v.After), Delta: int32(v.Delta), Team: int32(v.Team), Individual: int32(v.Individual)}
				}
				game.Players = append(game.Players, &gamev1.PlayerResult{
					Elo: elo, Place: int32(i + 1), Name: player.Name, PlayerId: player.ProfileID, Alias: player.Alias, Role: player.Role,
					Bonus: score.Bonus, TotalPoints: score.Total(),
					Details: &gamev1.ScoreDetails{
						Ci: score.Ci, Victory: score.Victory, BestMove: score.BestMove,
						Penalty: score.Penalty, Technical: score.Technical,
					},
				})
			}
		}
		result.Games = append(result.Games, game)
	}
	return result, nil
}
