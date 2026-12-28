package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
)

func (s *Service) SetRatingStatus(ctx context.Context, q *v.SetRatingStatusRequest) (*v.SetRatingStatusResponse, error) {
	if err := s.access.SetRatingStatus(ctx, q.EventId, q.Action); err != nil {
		return nil, apiError(err)
	}
	return &v.SetRatingStatusResponse{}, nil
}
