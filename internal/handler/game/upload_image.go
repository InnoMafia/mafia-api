package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
)

func (s *Service) UploadImage(ctx context.Context, q *v.UploadImageRequest) (*v.UploadImageResponse, error) {
	if err := s.access.Upload(ctx, q.Scope, q.Target, q.Image); err != nil {
		return nil, apiError(err)
	}
	return &v.UploadImageResponse{}, nil
}
