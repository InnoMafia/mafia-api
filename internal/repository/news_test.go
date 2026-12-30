package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func testNews(t *testing.T, db *Database, admin, member context.Context) {
	a := usecase.NewAccess(db, "one", "")
	post := usecase.NewsPost{Title: " Первая новость ", Body: "Описание"}
	run := func(action string, p usecase.NewsPost) usecase.NewsPage {
		t.Helper()
		page, err := a.ManageNews(admin, usecase.NewsCommand{Action: action, Post: p})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	public := func(n int) []usecase.NewsPost {
		t.Helper()
		page, err := a.ListNews(t.Context(), 0)
		if err != nil || len(page.Posts) != n {
			t.Fatalf("expected %d public posts, got %d: %v", n, len(page.Posts), err)
		}
		return page.Posts
	}
	for _, ctx := range []context.Context{t.Context(), member} {
		for _, action := range []string{"list", "draft", "publish", "delete"} {
			if _, err := a.ManageNews(ctx, usecase.NewsCommand{Action: action, Post: post}); !errors.Is(err, usecase.ErrGameForbidden) {
				t.Fatalf("unauthorized %s: %v", action, err)
			}
		}
	}
	draft := run("draft", post).Posts[0]
	if draft.Title != "Первая новость" || draft.PublishedAt != nil {
		t.Fatal("draft")
	}
	public(0)
	future := time.Now().Add(time.Hour)
	draft.PublishedAt = &future
	scheduled := run("schedule", draft).Posts[0]
	public(0)
	live := run("publish", scheduled).Posts[0]
	if public(1)[0].ID != live.ID {
		t.Fatal("publication")
	}
	if _, err := a.ManageNews(admin, usecase.NewsCommand{Action: "delete", Post: scheduled}); !errors.Is(err, usecase.ErrAdminConflict) {
		t.Fatal("stale revision")
	}
	next := run("publish", usecase.NewsPost{Title: "Вторая", Body: "Текст"}).Posts[0]
	if public(2)[0].ID != next.ID {
		t.Fatal("newest publication must come first")
	}
	if other, err := usecase.NewAccess(db, "two", "").ListNews(t.Context(), 0); err != nil || len(other.Posts) != 0 {
		t.Fatal("workspace isolation")
	}
	live.Title = "Правка"
	edited := run("publish", live).Posts[0]
	if !edited.PublishedAt.Equal(*live.PublishedAt) || public(2)[1].Title != "Правка" {
		t.Fatal("edit changed publication date or lost text")
	}
	hidden := run("draft", edited).Posts[0]
	if public(1)[0].ID != next.ID {
		t.Fatal("unpublished visible")
	}
	run("delete", hidden)
	run("delete", next)
	public(0)
}
