package usecase

import (
	"slices"
	"testing"

	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

func TestRatingTieBreaks(t *testing.T) {
	for _, method := range []string{"sum", "average", "weighted"} {
		d := Directory{Events: []Event{{ID: "r", Kind: "ratings", Method: method}}}
		st := judge.NewState()
		st.EventID = "r"
		result := "civilian"
		st.Outcome = &result
		for i, id := range []string{"a", "b", "c", "d", "e"} {
			d.Players = append(d.Players, Profile{ID: id})
			st.Players[i].ProfileID = id
			st.Players[i].Role = "civilian"
		}
		st.Players[2].Role = "sheriff"
		shot := st.Players[1].Seat
		st.Nights[0].Shot = &shot
		// Ci offsets a's penalty in the total only. c wins as Sheriff,
		// b was shot on night one, and d and e require a draw.
		st.Players[0].Penalty = 0.1
		g := GameRecord{State: st, CiEnabled: true, ciSeat: st.Players[0].Seat, ciPoints: 0.1}
		excluded := g
		excluded.State.Excluded = true
		excluded.State.Players = slices.Clone(st.Players)
		excluded.State.Players[0].Bonus = 2
		d.calculate([]GameRecord{g, excluded})
		rows := d.Events[0].Standings
		if len(rows) != 5 || rows[0].PlayerID != "c" || rows[1].PlayerID != "b" || rows[4].PlayerID != "a" {
			t.Fatal(method, rows)
		}
		for i, r := range rows {
			if r.Score != 1 || r.Games != 1 || r.Rank != i+1 {
				t.Fatal(method, rows)
			}
		}
		slices.Reverse(d.Players)
		for i := range d.Players {
			d.Players[i].Stats = Standing{}
		}
		d.calculate([]GameRecord{g})
		if !slices.Equal(d.Events[0].Standings, rows) {
			t.Fatal("draw changed on reload")
		}
	}
}

func TestRatingKeepsSelectedScoring(t *testing.T) {
	win := "civilian"
	st := judge.NewState()
	st.Outcome = &win
	st.EventID = "r"
	st.Players[0].ProfileID = "a"
	st.Players[0].Role = "civilian"
	st.Players[1].ProfileID = "b"
	st.Players[1].Role = "civilian"
	st.Players[1].Bonus = 0.1
	second := judge.NewState()
	second.EventID = "r"
	second.Outcome = &win
	second.Players[0].ProfileID = "a"
	second.Players[0].Role = "mafia"
	second.Players[0].Bonus = 0.2
	for _, tc := range []struct {
		method, leader string
		score          float64
	}{
		{"sum", "a", 1.2}, {"average", "b", 1.1}, {"weighted", "b", 1.1},
	} {
		d := Directory{Players: []Profile{{ID: "a"}, {ID: "b"}}, Events: []Event{{ID: "r", Kind: "ratings", Method: tc.method}}}
		d.calculate([]GameRecord{{State: st}, {State: second}})
		rows := d.Events[0].Standings
		if len(rows) != 2 || rows[0].PlayerID != tc.leader || rows[0].Score != tc.score || rows[1].Rank != 2 {
			t.Fatal(tc, rows)
		}
	}
}
