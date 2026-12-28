package game

import (
	"context"
	"encoding/json"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) Studio(ctx context.Context, q *v.StudioRequest) (*v.StudioResponse, error) {
	opt := usecase.StudioOptions{Slot: int(q.Channel)}
	if q.Settings != nil {
		h := usecase.DefaultHUD()
		raw, err := json.Marshal(q.Settings.AsMap())
		if err != nil || len(raw) > 4096 || json.Unmarshal(raw, &h) != nil {
			return nil, apiError(usecase.ErrEntry)
		}
		opt.Settings = &h
	}
	frame, err := s.access.Studio(ctx, q.EventId, q.Action, q.GameId, q.Scene, opt)
	if err != nil {
		return nil, apiError(err)
	}
	data, err := dataMessage(frame)
	return &v.StudioResponse{Data: data}, err
}
