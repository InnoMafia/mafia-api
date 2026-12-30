package usecase

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"math"
	"slices"
	"strings"
	"time"
)

const initialElo = 1000

type eloStanding struct {
	rating int
	games  int
}

type EloChange struct {
	After, Delta, Team, Individual int
}

// Turn zero-sum thousandths into whole points. Floor even negative values,
// then give the remaining points to the largest fractional remainders.
// Prefer the higher personal score on a tie, then use a reproducible draw
// independent of seat order.
func wholeElo(raw [10]int, merit [10]int, draw [10][sha256.Size]byte) (points [10]int) {
	var order, remainder [10]int
	left := 0
	for i, v := range raw {
		order[i] = i
		points[i] = v / 1000
		if v%1000 < 0 {
			points[i]--
		}
		remainder[i] = v - 1000*points[i]
		left -= points[i]
	}
	if left == 0 {
		return points
	}
	slices.SortFunc(order[:], func(a, b int) int {
		return cmp.Or(cmp.Compare(remainder[b], remainder[a]), cmp.Compare(merit[b], merit[a]), bytes.Compare(draw[a][:], draw[b][:]))
	})
	for _, i := range order[:left] {
		points[i]++
	}
	return points
}

func eloExclusion(g *GameRecord) string {
	if g.State.Outcome == nil {
		return "pending"
	}
	if g.State.Excluded {
		return "annulled"
	}
	if g.EloHidden {
		return "hidden"
	}
	if g.EloTest {
		return "test"
	}
	if !g.EloVerified {
		return "club"
	}
	if !g.EloAccounts || len(g.State.Players) != 10 {
		return "players"
	}
	var ids [10]string
	var dons, mafia, sheriffs int
	for i, p := range g.State.Players {
		if p.ProfileID == "" || strings.TrimSpace(p.Name) == "" || slices.Contains(ids[:i], p.ProfileID) {
			return "players"
		}
		ids[i] = p.ProfileID
		switch p.Role {
		case "don":
			dons++
		case "mafia":
			mafia++
		case "sheriff":
			sheriffs++
		case "civilian", "unassigned":
		default:
			return "roles"
		}
	}
	if dons != 1 || mafia != 2 || sheriffs != 1 {
		return "roles"
	}
	switch *g.State.Outcome {
	case "civilian", "mafia", "draw":
		return ""
	default:
		return "outcome"
	}
}

// Replay the same public history for every viewer. Corrections, annulments
// and restored games affect all later opponents without mutating protocols.
func calculateElo(games []GameRecord) map[string]eloStanding {
	ratings := make(map[string]eloStanding)
	var ordered []*GameRecord
	for i := range games {
		g := &games[i]
		g.Elo = nil
		g.EloExclusion = eloExclusion(g)
		if g.EloExclusion == "" {
			ordered = append(ordered, g)
		}
	}
	slices.SortFunc(ordered, func(a, b *GameRecord) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return cmp.Or(cmp.Compare(a.Number, b.Number), strings.Compare(a.ID, b.ID))
	})
	for _, g := range ordered {
		applyElo(g, ratings)
	}
	return ratings
}

func applyElo(g *GameRecord, ratings map[string]eloStanding) {
	var red, black, totalExtra int
	var extra [10]int
	var dark [10]bool
	for i, p := range g.State.Players {
		r, ok := ratings[p.ProfileID]
		if !ok {
			r.rating = initialElo
			ratings[p.ProfileID] = r
		}
		dark[i] = p.Role == "mafia" || p.Role == "don"
		if dark[i] {
			black += r.rating
		} else {
			red += r.rating
		}
		score := g.State.Score(p)
		// E2 caps net judge points per player before centering. Ci,
		// stage multipliers and other tournament points never enter Elo.
		net := score.Bonus + score.BestMove - score.Penalty - score.Technical
		extra[i] = int(math.Round(100 * min(1.0, max(-1.0, net))))
		totalExtra += extra[i]
	}
	gap := float64(black)/3 - float64(red)/7
	expected := 1 / (1 + math.Pow(10, gap/400))
	actual := 0.5
	switch *g.State.Outcome {
	case "civilian":
		actual = 1
	case "mafia":
		actual = 0
	}
	// Keep fractional precision only within this game. Team and personal
	// changes each balance independently, including draws.
	share := int(math.Round(4000 * (actual - expected)))
	var team, individual [10]int
	var draw [10][sha256.Size]byte
	for i, p := range g.State.Players {
		team[i] = 3 * share
		if dark[i] {
			team[i] = -7 * share
		}
		individual[i] = 4 * (10*extra[i] - totalExtra)
		draw[i] = sha256.Sum256([]byte(g.ID + "\x00" + p.ProfileID))
	}
	team = wholeElo(team, [10]int{}, draw)
	individual = wholeElo(individual, extra, draw)
	g.Elo = make([]EloChange, 10)
	for i, p := range g.State.Players {
		delta := team[i] + individual[i]
		r := ratings[p.ProfileID]
		r.games++
		r.rating += delta
		ratings[p.ProfileID] = r
		g.Elo[i] = EloChange{After: r.rating, Delta: delta, Team: team[i], Individual: individual[i]}
	}
}

// Use the same timestamps and integer adjustments as the official Elo replay.
func weeklyElo(games []GameRecord, now time.Time) map[string][]int32 {
	week := map[string][]int32{}
	const day = 24 * time.Hour
	for i := range games {
		g := &games[i]
		elapsed := now.Sub(g.CreatedAt)
		if elapsed < 0 || elapsed >= 7*day {
			continue
		}
		for j, change := range g.Elo {
			id := g.State.Players[j].ProfileID
			if week[id] == nil {
				week[id] = make([]int32, 7)
			}
			week[id][6-elapsed/day] += int32(change.Delta)
		}
	}
	return week
}
