package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) GetClubTreasury(ctx context.Context, q *v.GetClubTreasuryRequest) (*v.GetClubTreasuryResponse, error) {
	t, err := s.games.ClubTreasury(ctx, s.actor, s.club, q.Id)
	if err != nil {
		return nil, apiError(err)
	}
	out := &v.GetClubTreasuryResponse{Balance: int32(t.Balance), GamesPerMilestone: usecase.GamesPerMilestone}
	out.Spent, out.Shortfall = int32(t.Spent), int32(t.Shortfall)
	for _, item := range t.Styles {
		out.Styles = append(out.Styles, &v.ClubStyle{Key: item.Key, Price: int32(item.Price), Owned: item.Owned, Active: item.Active})
	}
	for _, r := range t.Rewards {
		out.Rewards = append(out.Rewards, &v.ClubReward{Kind: r.Kind, Count: int32(r.Count), PointsEach: int32(r.PointsEach)})
	}
	for _, r := range t.Recent {
		out.Recent = append(out.Recent, &v.ClubGameReward{GameId: r.GameID, Number: int32(r.Number), EventName: r.EventName, Date: r.Date, Wins: int32(r.Wins), Hosted: r.Hosted, Points: int32(r.Points)})
	}
	return out, nil
}
