package usecase

import (
	"math"
	"slices"

	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

// Ci belongs to the event distance, never to the saved judge state.
func (g *GameRecord) Score(p judge.Player) judge.Score {
	score := g.State.Score(p)
	if g.CiEnabled && g.ciSeat == p.Seat {
		score.Ci = g.ciPoints
	}
	return score
}

type ciKey struct {
	event, player string
	distance      int
}

type ciStats struct {
	games, shots int
}

// Rules 8.6.2–8.6.5. Consecutive stages with the same field size share
// one distance. A rating has a single distance, regardless of attendance.
func (g *GameRecord) ciDistance() int {
	round, distance := g.State.Round, 0
	for i, stage := range g.CiStages {
		if i > 0 && stage.Count != g.CiStages[i-1].Count {
			distance = i
		}
		if round <= stage.Rounds {
			return distance
		}
		round -= stage.Rounds
	}
	return distance
}

func (g *GameRecord) shotFirstNight(seat int) bool {
	s := &g.State
	// A best move after a first-day vote is not a night kill (§7.13).
	return len(s.Nights) > 0 && s.Nights[0].Shot != nil && *s.Nights[0].Shot == seat &&
		(len(s.Days) == 0 || !slices.Contains(s.Days[0].Out, seat))
}

func (g *GameRecord) firstRedShot() *judge.Player {
	s := &g.State
	for i := range s.Players {
		p := &s.Players[i]
		if g.shotFirstNight(p.Seat) && (p.Role == "civilian" || p.Role == "unassigned" || p.Role == "sheriff") {
			return p
		}
	}
	return nil
}

// Count every first-night red kill, even without a correct pick. Only
// qualifying games receive the final distance rate, including earlier games.
func calculateCi(games []GameRecord, removed map[string]bool) {
	stats := make(map[ciKey]ciStats)
	type award struct {
		game   *GameRecord
		key    ciKey
		factor float64
	}
	var awards []award
	for i := range games {
		g := &games[i]
		g.ciSeat, g.ciPoints = 0, 0
		s := &g.State
		if !g.CiEnabled || s.Outcome == nil || s.Excluded || removed[g.ID] {
			continue
		}
		key := ciKey{event: s.EventID, distance: g.ciDistance()}
		victim := g.firstRedShot()
		for j := range s.Players {
			p := &s.Players[j]
			if p.ProfileID == "" {
				continue
			}
			key.player = p.ProfileID
			v := stats[key]
			v.games++
			if p == victim {
				v.shots++
			}
			stats[key] = v
		}
		if victim == nil || victim.ProfileID == "" || s.Score(*victim).BestMove == 0 {
			continue
		}
		key.player = victim.ProfileID
		factor := 1.0
		switch *s.Outcome {
		case "mafia":
		case "civilian":
			factor = 0.5
		default:
			continue
		}
		g.ciSeat = victim.Seat
		awards = append(awards, award{g, key, factor})
	}
	for _, a := range awards {
		v := stats[a.key]
		b := max(4, int(math.Round(0.4*float64(v.games))))
		a.game.ciPoints = a.factor * 0.4 * float64(min(v.shots, b)) / float64(b)
	}
}
