package usecase

import "math"

// Persist only the published totals. A frozen table cannot expose a later
// result through its breakdown, awards or team ranking.
type FrozenTable struct {
	Rows, Teams         []Standing
	CiEnabled, TeamMode bool
	Totals              map[string]TableExtras
}
type TableExtras struct {
	Bonus     float64        `json:"bonus"`
	Penalties float64        `json:"penalties"`
	BestMove  float64        `json:"bestMove"`
	Ci        float64        `json:"ci"`
	Cents     map[string]int `json:"cents"`
}

func (s *Schedule) freezeTable() *FrozenTable {
	for i := range s.Games {
		s.Games[i].CiEnabled = s.Settings.CiEnabled
		s.Games[i].CiStages = s.Stages
	}
	calculateCi(s.Games, s.Removed)
	rows, teams := s.standings()
	totals := map[string]TableExtras{}
	for _, g := range s.Games {
		if g.State.Outcome == nil || g.State.Excluded || s.Removed[g.ID] {
			continue
		}
		for _, p := range g.State.Players {
			if p.ProfileID == "" || p.Name == "" {
				continue
			}
			t := totals[p.ProfileID]
			if t.Cents == nil {
				t.Cents = map[string]int{}
			}
			score := g.Score(p)
			t.Bonus += score.Bonus
			t.Penalties += score.Penalty + score.Technical
			t.BestMove += score.BestMove
			t.Ci += score.Ci
			extra := int(math.Round(100 * (score.Bonus + score.BestMove - score.Penalty - score.Technical)))
			role := string(p.Role)
			if role == "unassigned" {
				role = "civilian"
			}
			t.Cents["mvp"] += extra
			t.Cents[role] += extra
			totals[p.ProfileID] = t
		}
	}
	return &FrozenTable{Rows: rows, Teams: teams, Totals: totals, CiEnabled: s.Settings.CiEnabled, TeamMode: s.Settings.Teams}
}
