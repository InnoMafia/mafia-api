package usecase

import (
	"context"
	"errors"
	"time"
)

// TreasuryGame carries membership at the first result, not at query time.
type TreasuryGame struct {
	GameRecord
	Hosted, Tournament bool
	Members            []string
	FinishedAt         time.Time
}
type treasuryStore interface {
	ClubFunds(context.Context, string, string, string, *StyleSelection) (Treasury, error)
}
type ClubReward struct {
	Kind              string
	Count, PointsEach int
}
type GameReward struct {
	GameID, EventName, Date string
	Number, Wins, Points    int
	Hosted                  bool
}
type StyleSelection struct {
	Key            string
	ConfirmedPrice int
}
type ClubStyle struct {
	Key           string
	Price         int
	Owned, Active bool
}

var ErrStyleFunds = errors.New("В казне недостаточно поинтов")

type Treasury struct {
	purchased        map[string]int
	activeStyle      string
	Spent, Shortfall int
	Styles           []ClubStyle
	Balance          int
	Rewards          []ClubReward
	Recent           []GameReward
}

const GamesPerMilestone = 100
const gamePoints, winPoints = 10, 2

func (g *Games) ClubTreasury(ctx context.Context, actor GameActor, workspace, club string) (Treasury, error) {
	p := Rights(ctx)
	store, ok := g.repo.(treasuryStore)
	if !ok || !actor.canJudge(workspace) || p.ID == "" || club == "" || p.ClubID != club {
		return Treasury{}, ErrGameForbidden
	}
	return store.ClubFunds(ctx, workspace, club, p.ID, nil)
}

func (g *Games) SelectClubStyle(ctx context.Context, actor GameActor, workspace, club string, choice StyleSelection) error {
	p := Rights(ctx)
	store, ok := g.repo.(treasuryStore)
	if !ok || !actor.canJudge(workspace) || p.ID == "" || club == "" || p.ClubID != club || !p.Clubs[club] {
		return ErrGameForbidden
	}
	_, err := store.ClubFunds(ctx, workspace, club, p.ID, &choice)
	return err
}

// Use the paid price, even after catalog prices change. Reversed awards are
// offset by future earnings. They never remove a club's purchases.
func ClubBalance(created, now, resetAt time.Time, games []TreasuryGame, active string, purchases map[string]int) Treasury {
	t := calculateTreasury(created, now, games, resetAt)
	for _, price := range purchases {
		t.Spent += price
	}
	t.Shortfall = max(0, t.Spent-t.Balance)
	t.Balance = max(0, t.Balance-t.Spent)
	t.purchased = purchases
	t.activeStyle = active
	t.Styles = clubStyles()
	for i := range t.Styles {
		item := &t.Styles[i]
		item.Owned = item.Price == 0 || purchases[item.Key] > 0
		item.Active = item.Key == active
	}
	return t
}

func (t Treasury) Charge(choice StyleSelection) (int, error) {
	for _, item := range t.Styles {
		if item.Key != choice.Key {
			continue
		}
		if item.Owned {
			return 0, nil
		}
		if item.Price != choice.ConfirmedPrice {
			return 0, ErrEntry
		}
		if item.Price > t.Balance {
			return 0, ErrStyleFunds
		}
		return item.Price, nil
	}
	return 0, ErrEntry
}

// Recompute from the current protocols so that corrections and annulments
// also reverse milestones and bonuses without a second write path.
func anniversaries(created, now time.Time) int {
	if created.IsZero() || now.Before(created) {
		return 0
	}
	created, now = created.UTC(), now.UTC()
	years := now.Year() - created.Year()
	if created.AddDate(years, 0, 0).After(now) {
		years--
	}
	return years
}

func calculateTreasury(created, now time.Time, games []TreasuryGame, resetAt time.Time) Treasury {
	var account Treasury
	var hosted, wins, years int
	tournaments := make(map[string]bool)
	for i := range games {
		g := &games[i]
		if eloExclusion(&g.GameRecord) != "" {
			continue
		}
		entry := GameReward{GameID: g.ID, Number: g.Number, EventName: g.EventName, Date: g.FinishedAt.UTC().Format(time.RFC3339), Hosted: g.Hosted}
		if g.Hosted {
			hosted++
			entry.Points += gamePoints
			if g.Tournament && g.Closed {
				tournaments[g.State.EventID] = true
			}
		}
		for _, seat := range g.State.Players {
			if g.State.Score(seat).Victory == 0 {
				continue
			}
			for _, id := range g.Members {
				if seat.ProfileID == id {
					wins++
					entry.Wins++
					entry.Points += winPoints
					break
				}
			}
		}
		if entry.Points > 0 && len(account.Recent) < 10 {
			account.Recent = append(account.Recent, entry)
		}
	}
	years = max(0, anniversaries(created, now)-anniversaries(created, resetAt))
	account.Rewards = []ClubReward{
		{"games", hosted, gamePoints},
		{"wins", wins, winPoints},
		{"tournaments", len(tournaments), 100},
		{"milestones", hosted / GamesPerMilestone, 500},
		{"anniversaries", years, 1000},
	}
	for _, r := range account.Rewards {
		account.Balance += r.Count * r.PointsEach
	}
	return account
}

func clubStyles() []ClubStyle {
	var t Treasury
	t.Styles = []ClubStyle{{Key: "none"}}
	for _, key := range backgroundKeys {
		price := 500
		switch key {
		case "moonlight", "chicago", "midnight", "silver":
			price = 1000
		case "deco", "dune":
			price = 2000
		}
		t.Styles = append(t.Styles, ClubStyle{Key: key, Price: price})
	}
	return t.Styles
}
