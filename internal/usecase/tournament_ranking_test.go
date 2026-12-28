package usecase

import (
	"slices"
	"testing"

	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

func TestEventTieBreakPriority(t *testing.T) {
	// Make every loser better on the next criterion. Swapping the IDs also
	// verifies that the final draw cannot override an earlier comparison.
	for _, ids := range [][2]string{{"a", "b"}, {"b", "a"}} {
		for _, tc := range []struct {
			name          string
			first, second rankingRow
		}{
			{"score", rankingRow{Standing: Standing{Points: 2}}, rankingRow{Standing: Standing{Points: 1}, extraCents: 100}},
			{"extra", rankingRow{extraCents: 5}, rankingRow{Standing: Standing{Wins: 1}}},
			{"wins", rankingRow{Standing: Standing{Wins: 2}}, rankingRow{Standing: Standing{Wins: 1}, roleWins: 1}},
			{"special wins", rankingRow{roleWins: 1}, rankingRow{firstNight: 2}},
			{"first night", rankingRow{firstNight: 1}, rankingRow{}},
		} {
			tc.first.PlayerID, tc.second.PlayerID = ids[0], ids[1]
			tc.first.Games, tc.second.Games = 3, 3
			rows := rankingRows{ids[0]: &tc.first, ids[1]: &tc.second}.ranked("event", "sum")
			if rows[0].PlayerID != ids[0] || rows[0].Rank != 1 || rows[1].Rank != 2 {
				t.Fatalf("%s: %+v", tc.name, rows)
			}
		}
	}
}

func TestTournamentPlayersAndTeams(t *testing.T) {
	for _, winner := range []string{"civilian", "mafia"} {
		st := judge.NewState()
		st.Round = 1
		st.Outcome = &winner
		for i, id := range []string{"a", "b", "c", "d"} {
			st.Players[i].ProfileID = id
			st.Players[i].Role = winner
		}
		st.Players[2].Role = map[string]string{"civilian": "sheriff", "mafia": "don"}[winner]
		// Equal net extras after bonus, penalties, technical foul and best move.
		st.Players[0].Bonus = 0.4
		st.Players[0].Penalty = 0.1
		st.Players[0].TechFouls = []float64{0.3}
		st.Players[1].BestMove = []int{5}
		st.Players[4].Role = "mafia"
		st.Players[1].Penalty = 0.1
		shot := st.Players[1].Seat
		st.Nights[0].Shot = &shot
		st.Players[3].Bonus = 10
		s := Schedule{EventID: "x", Games: []GameRecord{{ID: "g", State: st}}}
		s.Settings.Teams = true
		s.Stages = []Stage{{Count: 10, Rounds: 1, Factor: 2}}
		for _, id := range []string{"a", "b", "c", "d"} {
			s.Members = append(s.Members, Participant{ID: id, Team: id, Confirmed: true, DQ: id == "d"})
		}
		s.Games = append(s.Games, GameRecord{ID: "removed", State: st})
		s.Games[1].State.Players = slices.Clone(st.Players)
		s.Games[1].State.Players[0].Bonus = 15
		s.Removed = map[string]bool{"removed": true}
		s.Games = append(s.Games, GameRecord{ID: "excluded", State: s.Games[1].State}, GameRecord{ID: "pending", State: s.Games[1].State})
		s.Games[2].State.Excluded = true
		s.Games[3].State.Outcome = nil
		players, teams := s.results()
		for _, rows := range [][]Standing{players, teams} {
			if len(rows) != 3 {
				t.Fatal(rows)
			}
			for i, id := range []string{"c", "b", "a"} {
				if rows[i].PlayerID != id || rows[i].Score != 2 || rows[i].Rank != i+1 || rows[i].Games != 1 {
					t.Fatal(winner, rows)
				}
			}
		}
	}
}

func TestTournamentNetExtrasBeatWins(t *testing.T) {
	st := judge.NewState()
	st.Round = 1
	win := "mafia"
	st.Outcome = &win
	st.Players[0].ProfileID = "won"
	st.Players[0].Role = "don"
	st.Players[0].Penalty = 0.5
	st.Players[1].ProfileID = "extra"
	st.Players[1].Bonus = 0.4
	st.Players[1].BestMove = []int{1}
	s := Schedule{EventID: "id", Games: []GameRecord{{State: st}}}
	s.Stages = []Stage{{Count: 10, Rounds: 1, Factor: 1}}
	rows, _ := s.results()
	if rows[0].PlayerID != "extra" || rows[0].Score != 0.5 || rows[1].Score != 0.5 {
		t.Fatal(rows)
	}
}
func TestTournamentStableDrawAndLegacyFinal(t *testing.T) {
	s := Schedule{EventID: "test"}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		s.Members = append(s.Members, Participant{ID: id, Confirmed: true})
	}
	before, _ := s.results()
	slices.Reverse(s.Members)
	after, _ := s.results()
	if !slices.Equal(before, after) {
		t.Fatal("draw changed on reload")
	}
	for i, row := range after {
		if row.Rank != i+1 {
			t.Fatal(after)
		}
	}
	s.Closed = true
	s.FinalRows = []Standing{{PlayerID: "b", Rank: 1}, {PlayerID: "a", Rank: 1}}
	final, _ := s.results()
	if final[0].PlayerID != "b" || final[1].Rank != 2 || s.FinalRows[1].Rank != 1 {
		t.Fatal(final, s.FinalRows)
	}
}
