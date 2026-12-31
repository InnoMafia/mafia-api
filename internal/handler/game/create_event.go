package game

import (
	"context"
	"encoding/json"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) CreateEvent(ctx context.Context, q *v.CreateEventRequest) (*v.CreateEventResponse, error) {
	e := usecase.Event{ID: q.Id, Name: q.Name, Kind: q.Kind, Method: q.Method, CiEnabled: q.CiEnabled, ClubID: q.ClubId, Logo: q.Logo}
	if q.TournamentSettings != nil {
		b, err := json.Marshal(q.TournamentSettings.AsMap())
		var settings usecase.TournamentSettings
		if err != nil || len(b) > 500000 || json.Unmarshal(b, &settings) != nil {
			return nil, apiError(usecase.ErrEntry)
		}
		e.InitialSettings = &settings
	}
	id, err := s.games.CreateEvent(ctx, s.actor, s.club, e)
	if err != nil {
		return nil, apiError(err)
	}
	return &v.CreateEventResponse{Id: id}, nil
}
