package judge

import (
	"errors"
	"slices"
	"testing"
)

func play(t *testing.T, state *State, command Command) {
	t.Helper()
	if err := state.Apply(command); err != nil {
		t.Fatalf("%s: %v", command.Type, err)
	}
}

func TestLastCandidateReceivesRemainingVotes(t *testing.T) {
	s := NewState()
	a, b := 1, 2
	for i := 1; i <= 3; i++ {
		play(t, &s, Command{Type: "rename", ID: &i, Name: "Test"})
	}
	play(t, &s, Command{Type: "nominate", ID: &a})
	play(t, &s, Command{Type: "nominate", ID: &b})
	one := 1.0
	play(t, &s, Command{Type: "voteCount", ID: &a, NumberValue: &one})
	view := s.View()
	if last := view.Election.Votes[1].Count; last == nil || *last != 2 {
		t.Fatalf("wrong auto count: %+v", view.Election.Votes)
	}
	play(t, &s, Command{Type: "endVote"})
	if len(s.Days) != 2 || !slices.Equal(s.Days[0].Out, []int{2}) {
		t.Fatalf("wrong result: %+v", s.Days)
	}
}

func TestSpeechPenaltyAndShuffleUseServerRules(t *testing.T) {
	s := NewState()
	a, b := 1, 2
	play(t, &s, Command{Type: "rename", ID: &a, Name: "A"})
	play(t, &s, Command{Type: "rename", ID: &b, Name: "B"})
	play(t, &s, Command{Type: "speechStarted", ID: &a, SpeechID: "test"})
	penalty := Command{Type: "extraSpeechPenalty", ID: &a, SpeechID: "test"}
	play(t, &s, penalty)
	if err := s.Apply(penalty); !errors.Is(err, ErrInvalidCommand) || s.player(a).Fouls != 2 {
		t.Fatalf("penalty must apply once: %v", err)
	}
	if err := s.Apply(Command{Type: "shuffleSeating"}); !errors.Is(err, ErrConfirmation) {
		t.Fatalf("shuffle without confirmation: %v", err)
	}
	play(t, &s, Command{Type: "shuffleSeating", Confirmed: true})
	if s.Players[1].Seat != a || s.Players[1].Fouls != 2 {
		t.Fatalf("shuffle did not preserve player data: %+v", s.Players[1])
	}
}

func TestLiveVoteDistribution(t *testing.T) {
	s := NewState()
	for i := 1; i <= 5; i++ {
		play(t, &s, Command{Type: "rename", ID: &i, Name: "Test"})
	}
	a, b, c := 1, 2, 3
	for _, id := range []int{a, b, c} {
		play(t, &s, Command{Type: "nominate", ID: &id})
	}
	check := func(want ...int) {
		t.Helper()
		for i, v := range s.View().Election.Votes {
			if v.Count == nil || *v.Count != want[i] {
				t.Fatalf("vote %d: got %v, want %d", i, v.Count, want[i])
			}
		}
	}
	check(0, 0, 5)
	for range 3 {
		play(t, &s, Command{Type: "voteCount", ID: &a, Delta: 1})
	}
	check(3, 0, 2)
	for range 3 {
		play(t, &s, Command{Type: "voteCount", ID: &b, Delta: 1})
	}
	check(3, 2, 0)
	play(t, &s, Command{Type: "voteCount", ID: &a, Delta: -1})
	check(2, 2, 1)
	play(t, &s, Command{Type: "endVote"})
	check(0, 5)
	play(t, &s, Command{Type: "voteVoter", ID: &a, Voter: &c})
	check(1, 4)
	if !slices.Equal(s.View().Election.Votes[1].Voters, []int{1, 2, 4, 5}) {
		t.Fatal("remaining voters must go to the last candidate")
	}
}
