package usecase

import (
	"math"
	"testing"

	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

func ciGame(outcome string) GameRecord {
	s := judge.NewState()
	s.EventID = "rating"
	s.Outcome = &outcome
	s.Players[0].ProfileID = "player"
	s.Players[0].Role = "sheriff"
	s.Players[0].BestMove = []int{2}
	s.Players[1].Role = "don"
	seat := 1
	s.Nights[0].Shot = &seat
	return GameRecord{State: s, CiEnabled: true}
}

func checkCi(t *testing.T, g GameRecord, want float64) {
	t.Helper()
	if got := g.Score(g.State.Players[0]).Ci; math.Abs(got-want) > 1e-10 {
		t.Fatalf("Ci = %v, want %v", got, want)
	}
}

func TestCiRecalculatesDistance(t *testing.T) {
	games := []GameRecord{ciGame("mafia"), ciGame("civilian"), ciGame("mafia"), ciGame("mafia"), ciGame("mafia"), ciGame("mafia"), ciGame("mafia")}
	games[1].State.Players[0].Role = "civilian"
	games[2].State.Players[0].BestMove = []int{3}
	games[3].State.EventID = "other"
	games[4].State.Excluded = true
	games[5].State.Outcome = nil
	games[6].State.Players[0].ProfileID = "other"
	calculateCi(games, nil)
	for i, want := range []float64{0.3, 0.15, 0, 0.1, 0, 0, 0.1} {
		checkCi(t, games[i], want)
	}
	d := Directory{Players: []Profile{{ID: "player"}}, Events: []Event{{ID: "rating", Method: "sum"}}}
	d.calculate(games)
	if row := d.Events[0].Standings[0]; row.Points != 1.65 || row.Wins != 1 || row.Games != 3 {
		t.Fatal(row)
	}
	for i := range games {
		games[i].CiEnabled = false
	}
	calculateCi(games, nil)
	for _, g := range games {
		checkCi(t, g, 0)
	}
}

func TestCiBaseAndCap(t *testing.T) {
	var games []GameRecord
	for i := 0; i < 5; i++ {
		games = append(games, ciGame("mafia"))
	}
	calculateCi(games, nil)
	checkCi(t, games[0], 0.4)
	for len(games) < 14 {
		g := ciGame("mafia")
		g.State.Nights[0].Shot = nil
		g.State.Players[0].Role = "mafia"
		games = append(games, g)
	}
	calculateCi(games, nil)
	checkCi(t, games[0], 2.0/6)
	checkCi(t, games[13], 0)
}

func TestCiIneligible(t *testing.T) {
	games := []GameRecord{ciGame("draw"), ciGame("mafia"), ciGame("mafia"), ciGame("mafia"), ciGame("mafia")}
	games[1].State.Players[0].Role = "mafia"
	games[2].State.Players[0].ProfileID = ""
	games[3].State.Days[0].Out = []int{1}
	games[4].State.Nights = append([]judge.Night{{}}, games[4].State.Nights...)
	calculateCi(games, nil)
	for _, g := range games {
		checkCi(t, g, 0)
	}
}

func TestTournamentCiStageDistance(t *testing.T) {
	s := Schedule{Games: []GameRecord{ciGame("mafia"), ciGame("mafia"), ciGame("mafia")}}
	s.Settings.CiEnabled = true
	s.Settings.Teams = true
	s.Members = []Participant{{ID: "player", Confirmed: true, Team: "club"}}
	s.Stages = []Stage{{Count: 20, Rounds: 1, Factor: 1}, {Count: 20, Rounds: 1, Factor: 2}, {Count: 10, Rounds: 1, Factor: 1}}
	for i := range s.Games {
		s.Games[i].State.Round = i + 1
	}
	rows, teams := s.results()
	checkCi(t, s.Games[0], 0.2)
	checkCi(t, s.Games[1], 0.2)
	checkCi(t, s.Games[2], 0.1)
	if rows[0].Points != 1.1 || teams[0].Points != 1.1 {
		t.Fatal(rows, teams)
	}
	if err := s.apply("cup", "finish", TournamentInput{}); err != nil || s.FinalRows[0].Points != 1.1 {
		t.Fatal(err, s.FinalRows)
	}
}
