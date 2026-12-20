package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
)

func (s *Service) PublishRound(ctx context.Context, q *v.PublishRoundRequest) (*v.PublishRoundResponse, error) {
	err := s.games.PublishRound(ctx, s.actor, s.club, q.EventId, int(q.Round), q.PlayerIds)
	if err != nil {
		return nil, apiError(err)
	}
	return &v.PublishRoundResponse{}, nil
}
