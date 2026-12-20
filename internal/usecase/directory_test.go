package usecase

import (
	"errors"
	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
	"testing"
)

type directoryStub struct {
	GameRepository
	DirectoryRepository
}

func TestDirectoryAccess(t *testing.T) {
	g := NewGames(directoryStub{})
	actor := GameActor{Memberships: map[string][]string{"blue": {"judge"}, "red": {"member"}}}
	if _, err := g.Directory(t.Context(), actor, "red"); !errors.Is(err, ErrGameForbidden) {
		t.Fatal(err)
	}
	if _, err := g.SavePlayer(t.Context(), actor, "red", Profile{}); !errors.Is(err, ErrGameForbidden) {
		t.Fatal(err)
	}
	if _, err := g.CreateEvent(t.Context(), actor, "red", Event{}); !errors.Is(err, ErrGameForbidden) {
		t.Fatal(err)
	}
	if err := g.PublishRound(t.Context(), actor, "red", "test", 1, nil); !errors.Is(err, ErrGameForbidden) {
		t.Fatal(err)
	}
	if normalize("@Impulse") != "impulse" || aliasPattern.MatchString(normalize("@@name")) {
		t.Fatal("alias normalization")
	}
}
func TestStandingRounding(t *testing.T) {
	s := Standing{Games: 48, Wins: 32, Points: 39.531}
	s.finish("weighted")
	if s.Score != 26.36 || s.Rate != 0.6667 {
		t.Fatalf("%+v", s)
	}
}
func TestTwoNamesakesAndGuest(t *testing.T) {
	d := Directory{Players: []Profile{{ID: "a"}, {ID: "b"}}, Events: []Event{{ID: "one", Method: "sum"}, {ID: "two", Minimum: 2}}}
	red := "civilian"
	state := judge.NewState()
	state.EventID = "one"
	state.Outcome = &red
	for i, id := range []string{"a", "b", ""} {
		state.Players[i].Name = "Same"
		state.Players[i].ProfileID = id
	}
	state.Players[1].Role = "mafia"
	other := state
	other.EventID = "two"
	pending := state
	pending.Outcome = nil
	d.calculate([]GameRecord{{State: state}, {State: other}, {State: pending}})
	rows := d.Events[0].Standings
	if len(rows) != 2 || rows[0].PlayerID != "a" || rows[0].Score != 1 || rows[1].Wins != 0 || len(d.Events[1].Standings) != 0 || d.Players[0].Stats.Games != 2 {
		t.Fatalf("%+v", d)
	}
}
func TestProfileSeating(t *testing.T) {
	s := judge.NewState()
	first, second := 1, 2
	cmd := judge.Command{ID: &first, Type: "rename", Name: "Same", ProfileID: "a", Alias: "one"}
	if err := s.Apply(cmd); err != nil {
		t.Fatal(err)
	}
	cmd.ID = &second
	if !errors.Is(s.Apply(cmd), judge.ErrInvalidCommand) {
		t.Fatal("duplicate profile allowed")
	}
	cmd.ProfileID = "b"
	cmd.Alias = "two"
	if err := s.Apply(cmd); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(judge.Command{Type: "shuffleSeating"}); err != nil || s.Players[0].ProfileID != "b" || s.Players[0].Alias != "two" {
		t.Fatal("lost association", err)
	}
	s.Round = 1
	if !errors.Is(s.Apply(cmd), judge.ErrInvalidCommand) || !errors.Is(s.Apply(judge.Command{Type: "shuffleSeating"}), judge.ErrInvalidCommand) {
		t.Fatal("tournament roster changed")
	}
}
