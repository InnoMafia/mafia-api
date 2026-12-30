package usecase

import "testing"

func TestPlayerGamePoints(t *testing.T) {
	for _, tc := range []struct {
		name, outcome             string
		bonus, penalty, technical float64
		want                      int
	}{
		{"victory", "civilian", 0, 0, 0, 10},
		{"win with bonus and penalties", "civilian", 0.5, 0.9, 1, 15},
		{"defeat with bonus", "mafia", 0.3, 0.5, 0, 3},
		{"penalties only", "mafia", 0, 1, 0.5, 0},
		{"draw", "draw", 0.1, 0, 0, 1},
		{"no rounding up", "civilian", 0.19, 0, 0, 11},
		{"negative bonus", "civilian", -0.1, 0, 0, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := eloFixture(tc.outcome)
			p := &g.State.Players[0]
			p.Bonus, p.Penalty, p.Technical = tc.bonus, tc.penalty, tc.technical
			p.BestMove = []int{8, 9, 10}
			if got := PlayerGamePoints(&g, "Player0"); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
	g := eloFixture("civilian")
	g.State.Players[0].Bonus = 0.5
	if PlayerGamePoints(&g, "other") != 0 {
		t.Fatal("nonparticipant")
	}
	g.State.Excluded = true
	if PlayerGamePoints(&g, "Player0") != 0 {
		t.Fatal("annulled game")
	}
	g.State.Excluded = false
	g.EloTest = true
	if PlayerGamePoints(&g, "Player0") != 0 {
		t.Fatal("test game")
	}
}

func TestProfileShop(t *testing.T) {
	s := NewPlayerShop(50, nil)
	choice := ProfileSelection{"background", "moonlight", 50}
	look, charge, err := s.Select(choice, nil)
	if err != nil || charge != 50 || look.CanEquip(nil) || look.Background != "moonlight" {
		t.Fatal(look, charge, err)
	}
	paid := []ProfileItem{{Category: "background", Key: "moonlight", Price: 50}}
	if !look.CanEquip(paid) {
		t.Fatal("owner blocked")
	}
	choice.ConfirmedPrice = 1
	if _, _, err = s.Select(choice, nil); err != ErrEntry {
		t.Fatal("accepted incorrect price")
	}
	choice.ConfirmedPrice = 50
	corrected := NewPlayerShop(20, paid)
	if corrected.Balance != 0 || corrected.Shortfall != 30 {
		t.Fatal(corrected)
	}
	look.Frame = "ruby"
	saved, charge, err := corrected.Select(choice, &look)
	if err != nil || saved != look || charge != 0 {
		t.Fatal(saved, charge, err)
	}
	choice.Key = "deco"
	if _, _, err = corrected.Select(choice, nil); err != ErrPlayerFunds {
		t.Fatal("overspend")
	}
	choice.Category = "frame"
	if _, _, err = s.Select(choice, nil); err != ErrEntry {
		t.Fatal("wrong category")
	}
}
