package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
)

func (s *Service) Studio(ctx context.Context, q *v.StudioRequest) (*v.StudioResponse, error) {
	frame, err := s.access.Studio(ctx, q.EventId, q.Action, q.GameId, q.Scene)
	if err != nil {
		return nil, apiError(err)
	}
	data, err := dataMessage(frame)
	return &v.StudioResponse{Data: data}, err
}
