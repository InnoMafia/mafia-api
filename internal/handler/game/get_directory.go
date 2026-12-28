package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) GetDirectory(ctx context.Context, q *v.GetDirectoryRequest) (*v.GetDirectoryResponse, error) {
	data, err := s.games.Directory(ctx, s.actor, s.club)
	if err != nil {
		return nil, apiError(err)
	}
	result := &v.GetDirectoryResponse{}
	for _, p := range data.Players {
		result.Players = append(result.Players, &v.PlayerProfile{Id: p.ID, Alias: p.Alias, Name: p.Name, City: p.City, ClubId: p.ClubID, Stats: standing(p.Stats)})
	}
	for _, c := range data.Clubs {
		result.Clubs = append(result.Clubs, &v.ClubProfile{Id: c.ID, Alias: c.Alias, Name: c.Name, City: c.City, Description: c.Description, Address: c.Address, Telegram: c.Telegram, Vk: c.VK, OwnerId: c.OwnerID})
	}
	for _, e := range data.Events {
		item := &v.Event{Id: e.ID, Name: e.Name, Kind: e.Kind, Method: e.Method, ClubId: e.ClubID, CiEnabled: e.CiEnabled, Rounds: int32(e.Rounds), Roster: e.Roster, Closed: e.Closed}
		if e.Kind == "tournaments" {
			settings := e.Tournament.Settings
			item.City, item.StartDate, item.Days = settings.City, settings.Date, int32(settings.Days)
			for _, stage := range e.Tournament.Stages {
				item.PlannedRounds += int32(stage.Rounds)
			}
		}
		for _, row := range e.Standings {
			item.Standings = append(item.Standings, standing(row))
		}
		result.Events = append(result.Events, item)
	}
	return result, nil
}
func standing(row usecase.Standing) *v.Standing {
	return &v.Standing{PlayerId: row.PlayerID, Games: int32(row.Games), Wins: int32(row.Wins), Rank: int32(row.Rank), Points: row.Points, Rate: row.Rate, Average: row.Average, Score: row.Score}

}
