package game

import (
	"context"
	"time"

	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func newsMessage(p usecase.NewsPost) *v.NewsPost {
	entry := &v.NewsPost{Id: p.ID, Title: p.Title, Body: p.Body, Category: p.Category, Revision: p.Revision}
	if p.PublishedAt != nil {
		entry.PublishedAt = p.PublishedAt.UTC().Format(time.RFC3339Nano)
	}
	return entry
}

func newsMessages(page usecase.NewsPage) []*v.NewsPost {
	posts := make([]*v.NewsPost, 0, len(page.Posts))
	for _, p := range page.Posts {
		posts = append(posts, newsMessage(p))
	}
	return posts
}

func (s *Service) ListNews(ctx context.Context, q *v.ListNewsRequest) (*v.ListNewsResponse, error) {
	page, err := s.access.ListNews(ctx, q.Offset)
	if err != nil {
		return nil, apiError(err)
	}
	return &v.ListNewsResponse{Posts: newsMessages(page), HasMore: page.HasMore}, nil
}
