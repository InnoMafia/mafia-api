package usecase

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

var (
	ErrGameForbidden = errors.New("judge permission is required for this club")
	ErrGameNotFound  = errors.New("game not found")
	ErrGameConflict  = errors.New("game changed; reload its current revision")
)

type GameActor struct {
	Memberships map[string][]string
}

func (a GameActor) canJudge(club string) bool {
	return club != "" && slices.Contains(a.Memberships[club], "judge")
}

type GameRecord struct {
	EloVerified, EloHidden, EloTest, EloAccounts bool
	EloExclusion                                 string
	Elo                                          []EloChange
	CiEnabled                                    bool
	CiStages                                     []Stage
	ciSeat                                       int
	ciPoints                                     float64
	JudgeID, EventName, ClubName, AnnulReason    string
	Archived, Closed                             bool
	CreatedAt                                    time.Time
	ID                                           string
	Number                                       int
	Revision                                     int
	State                                        judge.State
}

type PreviousSeating func() ([]judge.Player, error)

type GameRepository interface {
	CreateGame(context.Context, string, judge.State) (GameRecord, error)
	ListGames(context.Context, string) ([]GameRecord, error)
	GetGame(context.Context, string, string) (GameRecord, error)
	DeleteGame(context.Context, string, string) error
	UpdateGame(context.Context, string, string, int, func(*judge.State, PreviousSeating) error) (GameRecord, error)
}

type Games struct{ repo GameRepository }

func NewGames(repo GameRepository) *Games { return &Games{repo: repo} }

func (g *Games) CreateInEvent(ctx context.Context, actor GameActor, club string, hideRoles, namedVoting bool, eventID string) (GameRecord, error) {
	if !actor.canJudge(club) {
		return GameRecord{}, ErrGameForbidden
	}
	if eventID == "" {
		return GameRecord{}, ErrEntry
	}
	state := judge.NewState()
	state.EventID = eventID
	state.HideRoles, state.NamedVoting = hideRoles, namedVoting
	return g.repo.CreateGame(ctx, club, state)
}

func (g *Games) List(ctx context.Context, actor GameActor, club string) ([]GameRecord, error) {
	games, _, err := g.history(ctx, actor, club)
	return games, err
}

func (g *Games) history(ctx context.Context, actor GameActor, club string) ([]GameRecord, map[string]eloStanding, error) {
	if !actor.canJudge(club) {
		return nil, nil, ErrGameForbidden
	}
	games, err := g.repo.ListGames(ctx, club)
	if err != nil {
		return nil, nil, err
	}
	calculateCi(games, nil)
	return games, calculateElo(games), nil
}

func (g *Games) Get(ctx context.Context, actor GameActor, club, id string) (GameRecord, error) {
	if !actor.canJudge(club) {
		return GameRecord{}, ErrGameForbidden
	}
	return g.repo.GetGame(ctx, club, id)
}

func (g *Games) Delete(ctx context.Context, actor GameActor, club, id string) error {
	if !actor.canJudge(club) {
		return ErrGameForbidden
	}
	return g.repo.DeleteGame(ctx, club, id)
}

func (g *Games) Apply(ctx context.Context, actor GameActor, club, id string, revision int, command judge.Command) (GameRecord, error) {
	if !actor.canJudge(club) {
		return GameRecord{}, ErrGameForbidden
	}
	if revision < 1 {
		return GameRecord{}, judge.ErrInvalidCommand
	}
	if command.Type == "rename" && command.ProfileID != "" {
		r, err := g.directoryRepo(actor, club)
		if err != nil {
			return GameRecord{}, err
		}
		p, err := r.FindPlayer(ctx, club, command.ProfileID)
		if err != nil {
			return GameRecord{}, err
		}
		command.Name, command.Alias = p.Name, p.Alias
	}
	return g.repo.UpdateGame(ctx, club, id, revision, func(state *judge.State, previous PreviousSeating) error {
		if command.Type == "copySeating" {
			if state.Round > 0 {
				return ErrGameForbidden
			}
			players, err := previous()
			if err != nil {
				return err
			}
			return state.CopySeating(players, command.Confirmed)
		}
		return state.Apply(command)
	})
}
