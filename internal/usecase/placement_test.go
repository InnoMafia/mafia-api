package usecase

import (
	"fmt"
	"testing"
)

func TestSwissAndFinal(t *testing.T) {
	s := Schedule{EventID: "e", Profiles: map[string]Profile{}, Changed: map[string]bool{}}
	s.Stages = []Stage{{Name: "Swiss", Count: 20, Rounds: 2, Swiss: true, Factor: 2}, {Name: "Final", Count: 10, Rounds: 1, Final: true, Factor: 1}}
	ids := []string{}
	for i := range 20 {
		id := fmt.Sprintf("%02d", i)
		ids = append(ids, id)
		s.Members = append(s.Members, Participant{ID: id, Confirmed: true})
		s.Profiles[id] = Profile{ID: id, Name: id}
	}
	plan := func(action string, stage int) {
		t.Helper()
		if err := s.plan("e", action, TournamentInput{Stage: stage}); err != nil {
			t.Fatal(err)
		}
	}
	plan("create", 0)
	plan("create", 1)
	bad := TournamentInput{Seats: map[int][]string{1: {"00"}}}
	if s.plan("e", "import", bad) == nil || s.plan("e", "seat", bad) == nil {
		t.Fatal("invalid seats")
	}
	if err := s.plan("e", "import", TournamentInput{Seats: map[int][]string{1: ids}}); err != nil {
		t.Fatal(err)
	}
	if s.Games[2].State.Players[0].ProfileID != "" || s.plan("e", "seat", TournamentInput{}) == nil {
		t.Fatal("early Swiss round")
	}
	if s.plan("e", "seat", TournamentInput{Stage: 1}) == nil {
		t.Fatal("early final")
	}
	outcome := "draw"
	for i := range 2 {
		s.Games[i].State.Outcome = &outcome
	}
	plan("seat", 0)
	if s.Games[2].State.Players[0].ProfileID == "" {
		t.Fatal("empty round")
	}
	for i := range 4 {
		s.Games[i].State.Outcome = &outcome
	}
	// All games drawn: qualification must follow the same tournament
	// draw as the public table, not the lexicographically first IDs.
	rows, _ := s.results()
	qualified := map[string]bool{}
	for _, r := range rows[:10] {
		qualified[r.PlayerID] = true
	}
	plan("seat", 1)
	for _, p := range s.Games[4].State.Players {
		if !qualified[p.ProfileID] {
			t.Fatal("qualification", p.ProfileID)
		}
	}
}
