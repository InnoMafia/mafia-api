package judge

import "testing"

func TestTotalPoints(t *testing.T) {
	state := NewState()
	state.Players[0].Role = "mafia"
	state.Players[1].Role = "don"
	state.Players[2].Role = "mafia"
	state.Players[3].Role = "civilian"
	state.Players[4].Role = "sheriff"

	tests := []struct {
		name    string
		outcome string
		player  Player
		want    float64
	}{
		{name: "mafia wins", outcome: "mafia", player: Player{Role: "mafia"}, want: 1},
		{name: "don wins after elimination", outcome: "mafia", player: Player{Role: "don", Status: "voted"}, want: 1},
		{name: "civilian wins", outcome: "civilian", player: Player{Role: "civilian"}, want: 1},
		{name: "sheriff wins", outcome: "civilian", player: Player{Role: "sheriff"}, want: 1},
		{name: "default role wins with civilians", outcome: "civilian", player: state.Players[5], want: 1},
		{name: "legacy unassigned wins with civilians", outcome: "civilian", player: Player{Role: "unassigned"}, want: 1},
		{name: "legacy unassigned loses to mafia", outcome: "mafia", player: Player{Role: "unassigned"}},
		{name: "no points for misses", outcome: "mafia", player: Player{Role: "civilian", BestMove: []int{4, 5}}},
		{name: "don counts as one hit", outcome: "draw", player: Player{Role: "civilian", BestMove: []int{2, 4, 5}}, want: 0.1},
		{name: "two hits", outcome: "draw", player: Player{Role: "civilian", BestMove: []int{1, 3, 4}}, want: 0.3},
		{name: "three hits with victory and judge scores", outcome: "civilian", player: Player{Role: "civilian", BestMove: []int{1, 2, 3}, Bonus: 0.2, Penalty: 0.1, Technical: 0.3}, want: 1.4},
		{name: "second technical foul is doubled", outcome: "draw", player: Player{Role: "civilian", TechFouls: []float64{0.3, 0.6}}, want: -1.5},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state.Outcome = &test.outcome
			if got := state.Score(test.player).Total(); got != test.want {
				t.Errorf("TotalPoints() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestScoreDetails(t *testing.T) {
	state := NewState()
	outcome := "civilian"
	state.Outcome = &outcome
	state.Players[0].Role = "don"
	state.Players[1].Role = "mafia"
	player := Player{
		Role: "sheriff", BestMove: []int{1, 2, 3}, Bonus: 0.4,
		Penalty: 0.2, TechFouls: []float64{0.3, 0.6},
	}
	want := Score{Victory: 1, BestMove: 0.3, Bonus: 0.4, Penalty: 0.2, Technical: 1.5}
	if got := state.Score(player); got != want || got.Total() != 0 {
		t.Fatalf("score = %+v (total %v), want %+v (total 0)", got, got.Total(), want)
	}
}
