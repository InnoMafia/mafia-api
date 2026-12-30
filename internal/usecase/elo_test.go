package usecase

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

func eloFixture(winner string) GameRecord {
	st := judge.NewState()
	st.Outcome = &winner
	for i := range st.Players {
		p := &st.Players[i]
		p.Name = fmt.Sprintf("Player%d", i)
		p.ProfileID = p.Name
	}
	st.Players[0].Role = "sheriff"
	st.Players[7].Role = "don"
	st.Players[8].Role = "mafia"
	st.Players[9].Role = "mafia"
	return GameRecord{State: st, EloVerified: true, EloAccounts: true}
}
func TestEloE2(t *testing.T) {
	for _, c := range []struct {
		outcome    string
		red, black int
	}{{"civilian", 6, -14}, {"mafia", -6, 14}, {"draw", 0, 0}} {
		games := []GameRecord{eloFixture(c.outcome)}
		g := &games[0]
		g.CiEnabled = true
		g.ciSeat = 1
		g.ciPoints = 0.4
		p := &g.State.Players[0]
		p.Bonus = 0.5
		p.BestMove = []int{8, 9}
		p.Penalty = 0.1
		p.TechFouls = []float64{0.3}
		ratings := calculateElo(games)
		if len(g.Elo) != 10 || g.Elo[0].Team != c.red || g.Elo[7].Team != c.black || g.Elo[0].Individual != 1 || g.Elo[0].After != 1000+c.red+1 || ratings[p.ProfileID].games != 1 {
			t.Fatal(g.Elo, ratings)
		}
		p.Bonus = 100
		calculateElo(games)
		if g.Elo[0].Individual != 4 {
			t.Fatal(g.Elo)
		}
	}
}
func TestEloBalancedRounding(t *testing.T) {
	games := []GameRecord{eloFixture("civilian")}
	g := &games[0]
	g.ID = "rounding"
	g.State.Players[0].Bonus = 0.5
	calculateElo(games)
	if g.Elo[0] != (EloChange{After: 1008, Delta: 8, Team: 6, Individual: 2}) {
		t.Fatal(g.Elo)
	}
	before := map[string]EloChange{}
	var corrections int
	for i, p := range g.State.Players {
		before[p.ProfileID] = g.Elo[i]
		if g.Elo[i].Individual == -1 {
			corrections++
		}
	}
	if corrections != 2 {
		t.Fatal(g.Elo)
	}
	slices.Reverse(g.State.Players)
	calculateElo(games)
	for i, p := range g.State.Players {
		if g.Elo[i] != before[p.ProfileID] {
			t.Fatalf("rounding depends on seat for %s", p.ProfileID)
		}
	}
}

func TestEloEligibility(t *testing.T) {
	for _, change := range []func(*GameRecord){
		func(g *GameRecord) { g.State.Outcome = nil },
		func(g *GameRecord) { g.EloVerified = false },
		func(g *GameRecord) { g.EloAccounts = false },
		func(g *GameRecord) { g.EloHidden = true },
		func(g *GameRecord) { g.EloTest = true },
		func(g *GameRecord) { g.State.Players = g.State.Players[:9] },
		func(g *GameRecord) { g.State.Players[0].ProfileID = "" },
		func(g *GameRecord) { g.State.Players[0].ProfileID = g.State.Players[1].ProfileID },
		func(g *GameRecord) { g.State.Players[0].Role = "civilian" },
		func(g *GameRecord) { g.State.Players[7].Role = "mafia" },
	} {
		games := []GameRecord{eloFixture("mafia")}
		change(&games[0])
		if len(calculateElo(games)) != 0 || games[0].EloExclusion == "" || games[0].Elo != nil {
			t.Fatal(games)
		}
	}
}
func TestEloReplay(t *testing.T) {
	a, b := eloFixture("civilian"), eloFixture("civilian")
	a.Archived = true
	a.CreatedAt = time.Unix(1, 0)
	b.CreatedAt = time.Unix(2, 0)
	games := []GameRecord{b, a}
	calculateElo(games)
	if games[0].Elo[7].Team <= -14 || games[1].Elo[0].After != 1006 {
		t.Fatal(games)
	}
	before := slices.Clone(games[0].Elo)
	games[1].State.Excluded = true
	calculateElo(games)
	if games[1].Elo != nil || games[0].Elo[0].After != 1006 {
		t.Fatal(games)
	}
	games[1].State.Excluded = false
	slices.Reverse(games)
	calculateElo(games)
	if !slices.Equal(before, games[1].Elo) {
		t.Fatal(games)
	}
	*games[0].State.Outcome = "mafia"
	calculateElo(games)
	if games[1].Elo[7].Team >= -14 {
		t.Fatal(games)
	}
}

func TestEloSimulation(t *testing.T) {
	if testing.Short() {
		t.Skip("long simulation")
	}
	rng := rand.New(rand.NewPCG(1234, 3456))
	ratings := map[string]eloStanding{}
	players := make([]string, 100)
	for i := range players {
		players[i] = fmt.Sprintf("p%d", i)
	}
	game := eloFixture("civilian")
	for i := 0; i < 200000; i++ {
		rng.Shuffle(len(players), func(a, b int) { players[a], players[b] = players[b], players[a] })
		*game.State.Outcome = []string{"civilian", "mafia"}[rng.IntN(2)]
		for seat := range game.State.Players {
			p := &game.State.Players[seat]
			p.ProfileID = players[seat]
			p.Bonus = float64(rng.IntN(7)) / 10
			p.Penalty = float64(rng.IntN(4)) / 10
		}
		applyElo(&game, ratings)
		var team, individual int
		for j, c := range game.Elo {
			team += c.Team
			individual += c.Individual
			if c.Delta != c.Team+c.Individual || c.After != ratings[game.State.Players[j].ProfileID].rating {
				t.Fatal(i, j, c)
			}
		}
		if team != 0 || individual != 0 {
			t.Fatal(i, team, individual)
		}
	}
	sum, n := 0, 0
	for _, r := range ratings {
		sum += r.rating
		n += r.games
	}
	if n != 2000000 || sum != len(players)*initialElo {
		t.Fatal(sum, n)
	}
	t.Logf("200000 tables, %d player results, mean %.3f", n, float64(sum)/float64(len(players)))
}

func TestWeeklyElo(t *testing.T) {
	now := time.Now()
	var games []GameRecord
	for i, h := range []int{-1, 0, 1, 24, 167, 168} {
		g := eloFixture("civilian")
		g.CreatedAt = now.Add(-time.Duration(h) * time.Hour)
		g.Elo = []EloChange{{Delta: i + 1}}
		games = append(games, g)
	}
	games = append(games, eloFixture("mafia"))
	if got := weeklyElo(games, now)["Player0"]; !slices.Equal(got, []int32{5, 0, 0, 0, 0, 4, 5}) {
		t.Fatal(got)
	}
}
