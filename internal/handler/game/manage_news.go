package game

import (
	"context"
	"time"

	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) ManageNews(ctx context.Context, q *v.ManageNewsRequest) (*v.ManageNewsResponse, error) {
	cmd := usecase.NewsCommand{Action: q.Action, Offset: q.Offset}
	if p := q.Post; p != nil {
		cmd.Post = usecase.NewsPost{ID: p.Id, Title: p.Title, Body: p.Body, Category: p.Category, Revision: p.Revision}
		if q.Action == "schedule" {
			at, err := time.Parse(time.RFC3339, p.PublishedAt)
			if err != nil {
				return nil, apiError(usecase.ErrEntry)
			}
			cmd.Post.PublishedAt = &at
		}
	}
	page, err := s.access.ManageNews(ctx, cmd)
	if err != nil {
		return nil, apiError(err)
	}
	return &v.ManageNewsResponse{Posts: newsMessages(page), HasMore: page.HasMore}, nil
}
