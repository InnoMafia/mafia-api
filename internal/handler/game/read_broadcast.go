package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
)

func (s *Service) ReadBroadcast(ctx context.Context, q *v.ReadBroadcastRequest) (*v.ReadBroadcastResponse, error) {
	frame, err := s.access.Broadcast(ctx, q.Token)
	if err != nil {
		return nil, apiError(err)
	}
	data, err := dataMessage(frame)
	return &v.ReadBroadcastResponse{Data: data}, err
}
