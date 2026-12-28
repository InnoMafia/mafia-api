package usecase

import "slices"

// Older snapshots may contain shared places. Keep the published order and
// points intact and only number the copy returned to clients.
func numberedSnapshot(saved []Standing) []Standing {
	rows := slices.Clone(saved)
	for i := range rows {
		rows[i].Rank = i + 1
	}
	return rows
}

// Directory already receives history with the distance compensation applied.
func (s *Schedule) standings() ([]Standing, []Standing) {
	if s.Closed {
		return numberedSnapshot(s.FinalRows), numberedSnapshot(s.FinalTeams)
	}
	rows, teams := rankingRows{}, rankingRows{}
	for _, g := range s.Games {
		st := g.State
		if st.Outcome == nil || st.Excluded || s.Removed[g.ID] {
			continue
		}
		i, _ := stageAt(s.Stages, st.Round)
		if i < 0 {
			continue
		}
		for _, pl := range st.Players {
			if pl.ProfileID == "" {
				continue
			}
			rows.entry(pl.ProfileID).addGame(&g, pl, g.Score(pl), s.Stages[i].Factor)
		}
	}
	for _, m := range s.Members {
		if m.DQ {
			delete(rows, m.ID)
			continue
		}
		if !m.Confirmed {
			continue
		}
		r := rows.entry(m.ID)
		if s.Settings.Teams && m.Team != "" {
			t := teams.entry(m.Team)
			t.Games += r.Games
			t.Wins += r.Wins
			t.Points += r.Points
			t.extraCents += r.extraCents
			t.roleWins += r.roleWins
			t.firstNight += r.firstNight
		}
	}
	return rows.ranked(s.EventID, "sum"), teams.ranked(s.EventID, "sum")
}
