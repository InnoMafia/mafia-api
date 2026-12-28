package usecase

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"math"
	"slices"

	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

// Shared by ratings and tournaments. Tie-breaks never alter the event's
// scoring method or the points awarded by the judge.
type rankingRow struct {
	Standing
	extraCents int
	roleWins   int
	firstNight int
	draw       [sha256.Size]byte
}

type rankingRows map[string]*rankingRow

func (rows rankingRows) entry(id string) *rankingRow {
	if rows[id] == nil {
		rows[id] = &rankingRow{Standing: Standing{PlayerID: id}}
	}
	return rows[id]
}

func (r *rankingRow) addGame(g *GameRecord, p judge.Player, score judge.Score, factor float64) {
	r.Standing.add(p.ProfileID, score, factor)
	// Victory, Ci and stage multipliers affect the primary score only.
	r.extraCents += int(math.Round(100 * (score.Bonus + score.BestMove - score.Penalty - score.Technical)))
	if score.Victory > 0 && (p.Role == "don" || p.Role == "sheriff") {
		r.roleWins++
	}
	if g.shotFirstNight(p.Seat) {
		r.firstNight++
	}
}

// Section 8.7. The event UUID supplies one stable draw for every
// participant. Reordering the roster or reloading a page cannot reroll it.
func (rows rankingRows) ranked(eventID, method string) []Standing {
	ordered := make([]*rankingRow, 0, len(rows))
	for _, r := range rows {
		r.finish(method)
		r.draw = sha256.Sum256([]byte(eventID + "\x00" + r.PlayerID))
		ordered = append(ordered, r)
	}
	slices.SortFunc(ordered, func(a, b *rankingRow) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score),
			cmp.Compare(b.extraCents, a.extraCents),
			cmp.Compare(b.Wins, a.Wins),
			cmp.Compare(b.roleWins, a.roleWins),
			cmp.Compare(b.firstNight, a.firstNight),
			bytes.Compare(a.draw[:], b.draw[:]),
			cmp.Compare(a.PlayerID, b.PlayerID))
	})
	out := make([]Standing, len(ordered))
	for i, r := range ordered {
		out[i] = r.Standing
		out[i].Rank = i + 1
	}
	return out
}
