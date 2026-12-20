package game

import (
	"context"

	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
)

func (s *Service) DeleteClub(ctx context.Context, q *v.DeleteClubRequest) (*v.DeleteClubResponse, error) {
	if err := s.access.Delete(ctx, "club", q.Id); err != nil {
		return nil, apiError(err)
	}
	return &v.DeleteClubResponse{}, nil
}
