package usecase

import (
	"testing"
	"time"
)

func TestTreasury(t *testing.T) {
	created := time.Date(2024, 2, 12, 16, 30, 0, 0, time.UTC)
	now := created.AddDate(2, 0, 0)
	g := TreasuryGame{GameRecord: eloFixture("civilian"), Hosted: true, Tournament: true, Members: []string{"Player0", "Player7", "Player1"}}
	g.State.EventID = "cup"
	g.Closed = true
	games := make([]TreasuryGame, 100)
	for i := range games {
		games[i] = g
	}
	a := calculateTreasury(created, now, games)
	if a.Balance != 100*14+100+500+2000 || len(a.Recent) != 10 || a.Recent[0].Wins != 2 || a.Recent[0].Points != 14 {
		t.Fatal(a)
	}
	games[0].State.Excluded = true
	if b := calculateTreasury(created, now.Add(-time.Second), games); b.Balance != 99*14+100+1000 {
		t.Fatal(b)
	}
	g.Hosted = false
	if b := calculateTreasury(now, now, []TreasuryGame{g}); b.Balance != 4 {
		t.Fatal(b)
	}
	g.Hosted = true
	g.Closed = false
	draw := "draw"
	g.State.Outcome = &draw
	if b := calculateTreasury(now, now, []TreasuryGame{g}); b.Balance != 10 {
		t.Fatal(b)
	}
	g.Closed = true
	g.EloTest = true
	if b := calculateTreasury(now, now, []TreasuryGame{g}); b.Balance != 0 || len(b.Recent) != 0 {
		t.Fatal(b)
	}
}

func TestClubStyleCharge(t *testing.T) {
	now := time.Now()
	account := ClubBalance(now.AddDate(-1, 0, 0), now, nil, "none", nil)
	for _, test := range []struct {
		key           string
		price, charge int
		err           error
	}{
		{"city", 1000, 1000, nil},
		{"monogram", 1, 0, ErrEntry},
		{"city", 0, 0, ErrEntry},
		{"seal", 2000, 0, ErrStyleFunds},
		{"other", 0, 0, ErrEntry},
		{"none", 0, 0, nil},
	} {
		got, err := account.Charge(StyleSelection{Key: test.key, ConfirmedPrice: test.price})
		if err != test.err || got != test.charge {
			t.Fatal(test, got, err)
		}
	}
	reversed := ClubBalance(now, now, nil, "city", map[string]int{"city": 1000})
	if reversed.Balance != 0 || reversed.Shortfall != 1000 || reversed.Spent != 1000 {
		t.Fatal(reversed)
	}
	if charge, err := reversed.Charge(StyleSelection{Key: "city", ConfirmedPrice: 1000}); err != nil || charge != 0 {
		t.Fatal(charge, err)
	}
}
