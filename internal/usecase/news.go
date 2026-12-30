package usecase

import (
	"context"
	"strings"
	"time"
)

type NewsPost struct {
	ID, Title, Body, Category string
	PublishedAt               *time.Time
	Revision                  int32
}

type NewsPage struct {
	Posts   []NewsPost
	HasMore bool
}

type NewsCommand struct {
	Action string
	Post   NewsPost
	Offset int32
}

type NewsStore interface {
	ListNews(context.Context, string, int32) (NewsPage, error)
	ManageNews(context.Context, string, NewsCommand) (NewsPage, error)
}

func (a *Access) ListNews(ctx context.Context, offset int32) (NewsPage, error) {
	if offset < 0 {
		return NewsPage{}, ErrEntry
	}
	return a.db.ListNews(ctx, a.workspace, offset)
}

func (a *Access) ManageNews(ctx context.Context, cmd NewsCommand) (NewsPage, error) {
	actor := Rights(ctx)
	if !actor.Admin || actor.ID == "" {
		return NewsPage{}, ErrGameForbidden
	}
	if cmd.Offset < 0 {
		return NewsPage{}, ErrEntry
	}
	post := &cmd.Post
	switch cmd.Action {
	case "list":
		return a.db.ManageNews(ctx, a.workspace, cmd)
	case "delete":
		if post.ID == "" {
			return NewsPage{}, ErrEntry
		}
	case "draft", "publish", "schedule":
		post.Title = strings.TrimSpace(post.Title)
		post.Body = strings.TrimSpace(post.Body)
		if !validText(post.Title, 1, 120) || strings.ContainsAny(post.Title, "\r\n") || !validText(post.Body, 1, 5000) {
			return NewsPage{}, invalid("Заполните заголовок до 120 символов и текст до 5000 символов")
		}
		switch post.Category {
		case "":
			post.Category = "update"
		case "update", "feature", "announcement", "maintenance":
		default:
			return NewsPage{}, ErrEntry
		}
		if cmd.Action == "schedule" {
			if post.PublishedAt == nil || !post.PublishedAt.After(time.Now()) {
				return NewsPage{}, invalid("Выберите дату и время в будущем")
			}
		} else {
			post.PublishedAt = nil
		}
	default:
		return NewsPage{}, ErrEntry
	}
	if (post.ID == "" && post.Revision != 0) || (post.ID != "" && (post.Revision <= 0 || !validText(post.ID, 1, 64))) {
		return NewsPage{}, ErrEntry
	}
	return a.db.ManageNews(ctx, a.workspace, cmd)
}
