package judge

import (
	"errors"
	"strings"
)

var (
	ErrNoSeating       = errors.New("У предыдущей игры нет рассадки для переноса.")
	ErrSeatingStarted  = errors.New("После начала игры перенос рассадки недоступен.")
	ErrDifferentRoster = errors.New("Состав стола изменился. Перенос нарушит опубликованную рассадку турнира.")
)

// CopySeating uses display order. Seat IDs and all game-specific fields belong to the destination.
func (s *State) CopySeating(source []Player, confirmed bool) error {
	if s.ActivityStarted || s.Outcome != nil {
		return ErrSeatingStarted
	}
	if len(source) != seats || len(s.Players) != seats {
		return ErrNoSeating
	}
	occupied, hasNames := false, false
	roster := map[string]bool{}
	for _, p := range s.Players {
		occupied = occupied || strings.TrimSpace(p.Name) != ""
		roster[p.ProfileID] = true
	}
	for _, p := range source {
		hasNames = hasNames || strings.TrimSpace(p.Name) != ""
		if s.Round > 0 {
			if p.ProfileID == "" || !roster[p.ProfileID] {
				return ErrDifferentRoster
			}
			delete(roster, p.ProfileID)
		}
	}
	if !hasNames {
		return ErrNoSeating
	}
	if occupied && !confirmed {
		return ErrConfirmation
	}
	for i, p := range source {
		dst := &s.Players[i]
		dst.Name, dst.ProfileID, dst.Alias = p.Name, p.ProfileID, p.Alias
	}
	s.refreshOpener(Command{Type: "copySeating"})
	return nil
}
