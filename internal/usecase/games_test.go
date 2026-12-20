package usecase

import (
	"context"
	"errors"
	"testing"

	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

type createGameRepository struct {
	GameRepository
	club string
}

func (r *createGameRepository) CreateGame(_ context.Context, club string, state judge.State) (GameRecord, error) {
	r.club = club
	return GameRecord{State: state}, nil
}

func TestCreateGameRequiresJudgeInClub(t *testing.T) {
	for _, test := range []struct {
		name        string
		memberships map[string][]string
		allowed     bool
	}{
		{"judge of target club", map[string][]string{"club": {"judge"}}, true},
		{"member", map[string][]string{"club": {"member"}}, false},
		{"owner without judge role", map[string][]string{"club": {"owner"}}, false},
		{"judge of another club", map[string][]string{"club": {"member"}, "other": {"judge"}}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &createGameRepository{}
			game, err := NewGames(repo).CreateInEvent(t.Context(), GameActor{Memberships: test.memberships}, "club", true, false, "rating")
			if !test.allowed {
				if !errors.Is(err, ErrGameForbidden) || repo.club != "" {
					t.Fatalf("unexpected result: %v, club=%q", err, repo.club)
				}
				return
			}
			if err != nil || repo.club != "club" || len(game.State.Players) != 10 || !game.State.HideRoles {
				t.Fatalf("game was not created with its settings: %v", err)
			}
		})
	}
}

type deleteGameRepository struct {
	GameRepository
	club string
	id   string
}

func (r *deleteGameRepository) DeleteGame(_ context.Context, club, id string) error {
	r.club, r.id = club, id
	return nil
}

func TestDeleteGameRequiresJudgeInClub(t *testing.T) {
	repo := &deleteGameRepository{}
	games := NewGames(repo)
	for _, actor := range []GameActor{
		{Memberships: map[string][]string{"club": {"member"}}},
		{Memberships: map[string][]string{"club": {"owner"}, "other": {"judge"}}},
	} {
		if err := games.Delete(t.Context(), actor, "club", "game"); !errors.Is(err, ErrGameForbidden) || repo.id != "" {
			t.Fatalf("unauthorized game deletion: %v, id=%q", err, repo.id)
		}
	}
	judge := GameActor{Memberships: map[string][]string{"club": {"judge"}}}
	if err := games.Delete(t.Context(), judge, "club", "game"); err != nil || repo.club != "club" || repo.id != "game" {
		t.Fatalf("game deletion failed: %v, club=%q, id=%q", err, repo.club, repo.id)
	}
}
