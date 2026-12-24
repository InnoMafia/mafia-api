package game

import (
	"context"
	"encoding/json"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) Tournament(ctx context.Context, q *v.TournamentRequest) (*v.TournamentResponse, error) {
	var in usecase.TournamentInput
	if q.Data != nil {
		b, err := json.Marshal(q.Data.AsMap())
		limit := 500000
		if q.Action == "settings" || q.Action == "identity" {
			limit = 2 << 20
		}
		if err != nil || len(b) > limit || json.Unmarshal(b, &in) != nil {
			return nil, apiError(usecase.ErrEntry)
		}
	}
	out, err := s.access.Tournament(ctx, q.EventId, q.Action, int(q.Version), in)
	if err != nil {
		return nil, apiError(err)
	}
	data, err := dataMessage(out)
	return &v.TournamentResponse{Data: data}, err
}
