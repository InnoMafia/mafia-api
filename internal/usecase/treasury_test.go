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
	a := calculateTreasury(created, now, games, time.Time{})
	if a.Balance != 100*14+100+500+2000 || len(a.Recent) != 10 || a.Recent[0].Wins != 2 || a.Recent[0].Points != 14 {
		t.Fatal(a)
	}
	games[0].State.Excluded = true
	if b := calculateTreasury(created, now.Add(-time.Second), games, time.Time{}); b.Balance != 99*14+100+1000 {
		t.Fatal(b)
	}
	g.Hosted = false
	if b := calculateTreasury(now, now, []TreasuryGame{g}, time.Time{}); b.Balance != 4 {
		t.Fatal(b)
	}
	g.Hosted = true
	g.Closed = false
	draw := "draw"
	g.State.Outcome = &draw
	if b := calculateTreasury(now, now, []TreasuryGame{g}, time.Time{}); b.Balance != 10 {
		t.Fatal(b)
	}
	g.Closed = true
	g.EloTest = true
	if b := calculateTreasury(now, now, []TreasuryGame{g}, time.Time{}); b.Balance != 0 || len(b.Recent) != 0 {
		t.Fatal(b)
	}
}

func TestClubStyleCharge(t *testing.T) {
	now := time.Now()
	account := ClubBalance(now.AddDate(-1, 0, 0), now, time.Time{}, nil, "none", nil)
	for _, test := range []struct {
		key           string
		price, charge int
		err           error
	}{
		{"moonlight", 1000, 1000, nil},
		{"amethyst", 1, 0, ErrEntry},
		{"moonlight", 0, 0, ErrEntry},
		{"deco", 2000, 0, ErrStyleFunds},
		{"other", 0, 0, ErrEntry},
		{"none", 0, 0, nil},
	} {
		got, err := account.Charge(StyleSelection{Key: test.key, ConfirmedPrice: test.price})
		if err != test.err || got != test.charge {
			t.Fatal(test, got, err)
		}
	}
	reversed := ClubBalance(now, now, time.Time{}, nil, "moonlight", map[string]int{"moonlight": 1000})
	if reversed.Balance != 0 || reversed.Shortfall != 1000 || reversed.Spent != 1000 {
		t.Fatal(reversed)
	}
	if charge, err := reversed.Charge(StyleSelection{Key: "moonlight", ConfirmedPrice: 1000}); err != nil || charge != 0 {
		t.Fatal(charge, err)
	}
}

func TestShopResetAndPaidCatalog(t *testing.T) {
	created := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	reset := created.AddDate(3, 2, 0)
	t0 := ClubBalance(created, reset, reset, nil, "none", nil)
	t1 := ClubBalance(created, created.AddDate(4, 0, 0), reset, nil, "none", nil)
	if t0.Balance != 0 || t1.Balance != 1000 || len(t0.Styles) != 11 {
		t.Fatal(t0, t1)
	}
	categories := map[string]map[string]bool{}
	for _, item := range NewPlayerShop(0, nil).Items {
		if item.Price <= 0 || item.Owned {
			t.Fatal(item)
		}
		if categories[item.Category] == nil {
			categories[item.Category] = map[string]bool{}
		}
		categories[item.Category][item.Key] = true
	}
	for _, k := range []string{"frame", "background", "nicknameColor"} {
		if len(categories[k]) != 10 {
			t.Fatal(k)
		}
	}
	for _, item := range t0.Styles[1:] {
		if !categories["background"][item.Key] || item.Price <= 0 || item.Owned {
			t.Fatal(item)
		}
	}
}
