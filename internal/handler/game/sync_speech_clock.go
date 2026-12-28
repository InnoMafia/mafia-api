package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) SyncSpeechClock(ctx context.Context, q *v.SyncSpeechClockRequest) (*v.SyncSpeechClockResponse, error) {
	err := s.access.SyncClock(ctx, q.Id, usecase.SpeechClock{Speaker: int(q.Speaker), Remaining: int(q.RemainingMs), Running: q.Running})
	if err != nil {
		return nil, apiError(err)
	}
	return &v.SyncSpeechClockResponse{}, nil
}
