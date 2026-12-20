package game

import (
	"context"

	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
)

func (s *Service) DeleteEvent(ctx context.Context, q *v.DeleteEventRequest) (*v.DeleteEventResponse, error) {
	if err := s.access.Delete(ctx, "event", q.Id); err != nil {
		return nil, apiError(err)
	}
	return &v.DeleteEventResponse{}, nil
}
