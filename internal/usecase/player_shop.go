package usecase

import (
	"context"
	"errors"
	"math"
)

const PointsPerWin = 10

var ErrPlayerFunds = errors.New("Недостаточно поинтов")

type ProfileItem struct {
	Category, Key string
	Price         int
	Owned         bool
}

type PlayerShop struct {
	Balance, Shortfall int
	Items              []ProfileItem
}

type ProfileSelection struct {
	Category, Key  string
	ConfirmedPrice int
}

type playerShopStore interface {
	PlayerShop(context.Context, string, string, *ProfileSelection) (PlayerShop, error)
}

func (g *Games) PlayerShop(ctx context.Context, actor GameActor, workspace string, choice *ProfileSelection) (PlayerShop, error) {
	player := Rights(ctx).ID
	repo, ok := g.repo.(playerShopStore)
	if !ok || !actor.canJudge(workspace) || player == "" {
		return PlayerShop{}, ErrGameForbidden
	}
	return repo.PlayerShop(ctx, workspace, player, choice)
}

var premium = []ProfileItem{
	{Category: "background", Key: "moonlight", Price: 50},
	{Category: "background", Key: "amethyst", Price: 50},
	{Category: "background", Key: "deco", Price: 50},
	{Category: "frame", Key: "orbit", Price: 30},
	{Category: "frame", Key: "prism", Price: 30},
	{Category: "frame", Key: "carat", Price: 30},
	{Category: "nicknameColor", Key: "lagoon", Price: 10},
	{Category: "nicknameColor", Key: "sakura", Price: 10},
	{Category: "nicknameColor", Key: "amber", Price: 10},
}

func premiumKey(category, key string) bool {
	for _, item := range premium {
		if item.Category == category && item.Key == key {
			return true
		}
	}
	return false
}

func (a *ProfileAppearance) field(category string) *string {
	switch category {
	case "frame":
		return &a.Frame
	case "background":
		return &a.Background
	case "nicknameColor":
		return &a.NicknameColor
	}
	return nil
}

// Saving profile settings may equip purchases but must never trigger a debit.
func (a ProfileAppearance) CanEquip(purchases []ProfileItem) bool {
	if !a.valid() {
		return false
	}
	for _, item := range premium {
		if *a.field(item.Category) != item.Key {
			continue
		}
		found := false
		for _, paid := range purchases {
			if paid.Category == item.Category && paid.Key == item.Key {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// PlayerGamePoints counts only complete tenths of the positive judge bonus.
// Penalties, best move and Ci do not affect the player's shop balance.
func PlayerGamePoints(g *GameRecord, player string) int {
	if eloExclusion(g) != "" {
		return 0
	}
	for _, seat := range g.State.Players {
		if seat.ProfileID != player {
			continue
		}
		score := g.State.Score(seat)
		// Judge scores are stored to two decimal places.
		points := max(0, int(math.Round(score.Bonus*100))/10)
		if score.Victory > 0 {
			points += PointsPerWin
		}
		return points
	}
	return 0
}

// Recalculate earnings from eligible results and use historical purchase prices.
// Corrections never revoke an already purchased item.
func NewPlayerShop(earned int, purchases []ProfileItem) PlayerShop {
	amount := earned
	owned := make(map[[2]string]bool)
	for _, p := range purchases {
		amount -= p.Price
		owned[[2]string{p.Category, p.Key}] = true
	}
	s := PlayerShop{Balance: max(0, amount), Shortfall: max(0, -amount)}
	for _, item := range premium {
		item.Owned = owned[[2]string{item.Category, item.Key}]
		s.Items = append(s.Items, item)
	}
	return s
}

func (s PlayerShop) Select(choice ProfileSelection, current *ProfileAppearance) (ProfileAppearance, int, error) {
	var look ProfileAppearance
	if current == nil {
		look = ProfileAppearance{Frame: "none", Background: "base", NicknameColor: "white"}
	} else {
		look = *current
	}
	for _, item := range s.Items {
		if choice.Category != item.Category || choice.Key != item.Key {
			continue
		}
		charge := 0
		if !item.Owned {
			if item.Price != choice.ConfirmedPrice {
				return look, 0, ErrEntry
			}
			if item.Price > s.Balance {
				return look, 0, ErrPlayerFunds
			}
			charge = item.Price
		}
		*look.field(item.Category) = item.Key
		return look, charge, nil
	}
	return look, 0, ErrEntry
}
