package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) CreateEvent(ctx context.Context, q *v.CreateEventRequest) (*v.CreateEventResponse, error) {
	id, err := s.games.CreateEvent(ctx, s.actor, s.club, usecase.Event{ID: q.Id, Name: q.Name, Kind: q.Kind, Method: q.Method, Minimum: int(q.Minimum), ClubID: q.ClubId})
	if err != nil {
		return nil, apiError(err)
	}
	return &v.CreateEventResponse{Id: id}, nil
}
