package judge

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"unicode/utf8"
)

var ErrInvalidCommand = errors.New("invalid game command")
var ErrConfirmation = errors.New("game command requires confirmation")

type Command struct {
	ProfileID   string
	Alias       string
	Type        string
	ID          *int
	Name        string
	Role        string
	Delta       int
	Field       string
	Picks       []int
	NumberValue *float64
	BoolValue   *bool
	TextValue   *string
	SpeechID    string
	Index       int
	Voter       *int
	Round       string
	Confirmed   bool
	Eliminate   bool
	Key         string
	Notes       string
}

func (s *State) Apply(command Command) error {
	if command.ID != nil && s.player(*command.ID) == nil {
		return ErrInvalidCommand
	}
	var err error
	if s.Round > 0 && (command.Type == "rename" || command.Type == "shuffleSeating") {
		return ErrInvalidCommand
	}
	switch command.Type {
	case "rename", "role", "toggleRemoval", "foul", "techFoul", "undoTechFoul", "score", "bestMove":
		err = s.applyPlayer(command)
	case "speechStarted", "extraSpeechPenalty":
		err = s.applySpeech(command)
	case "night":
		err = s.applyNight(command)
	case "addReport", "deleteReport", "reportPicks", "reportNotes":
		err = s.applyReport(command)
	case "nominate", "voteCount", "voteVoter", "endVote", "lift", "review", "cancelReview":
		err = s.applyVote(command)
	case "shuffleSeating":
		err = s.shuffle(command.Confirmed)
	case "notes":
		if utf8.RuneCountInString(command.Notes) > 2000 {
			return ErrInvalidCommand
		}
		s.Notes = command.Notes
	case "setting":
		value := command.BoolValue
		if value == nil {
			return ErrInvalidCommand
		}
		switch command.Key {
		case "hideRoles":
			s.HideRoles = *value
		case "namedVoting":
			s.NamedVoting = *value
		default:
			return ErrInvalidCommand
		}
	case "outcome":
		outcome := command.TextValue
		if outcome != nil && !slices.Contains([]string{"civilian", "mafia", "draw"}, *outcome) {
			return ErrInvalidCommand
		}
		s.Outcome = outcome
	default:
		return ErrInvalidCommand
	}
	if err != nil {
		return err
	}
	s.recordActivity(command.Type)
	s.refreshOpener(command)
	return nil
}

func (s *State) recordActivity(kind string) {
	if s.ActivityStarted {
		return
	}
	switch kind {
	case "rename", "setting", "shuffleSeating":
		return
	case "notes":
		s.ActivityStarted = strings.TrimSpace(s.Notes) != ""
	default:
		s.ActivityStarted = true
	}
}

func (s *State) refreshOpener(command Command) {
	day := s.currentDay()
	if day.Morning && len(s.Days) > 1 {
		day.Opener = s.nextOpener(s.Days[len(s.Days)-2].Opener)
	}
	if len(s.Days) != 1 || len(day.Main) != 0 {
		return
	}
	eligible := s.eligible()
	if len(eligible) == 0 {
		return
	}
	restoredBeforeSpeech := command.Type == "toggleRemoval" && command.ID != nil && *command.ID == eligible[0] && s.Speech == nil
	if !s.ActivityStarted || !slices.Contains(eligible, day.Opener) || restoredBeforeSpeech {
		day.Opener = eligible[0]
	}
}

func (s *State) applyPlayer(command Command) error {
	if command.ID == nil {
		return ErrInvalidCommand
	}
	p := s.player(*command.ID)
	switch command.Type {
	case "rename":
		if utf8.RuneCountInString(command.Name) > 256 {
			return ErrInvalidCommand
		}
		if command.ProfileID != "" {
			for _, other := range s.Players {
				if other.Seat != p.Seat && other.ProfileID == command.ProfileID {
					return ErrInvalidCommand
				}
			}
		}
		p.Name, p.ProfileID, p.Alias = command.Name, command.ProfileID, command.Alias
	case "role":
		if !slices.Contains([]string{"unassigned", "civilian", "sheriff", "mafia", "don"}, command.Role) {
			return ErrInvalidCommand
		}
		p.Role = command.Role
	case "toggleRemoval":
		if p.Status == "removed" {
			p.Status = "alive"
			return nil
		}
		if strings.TrimSpace(p.Name) != "" && s.status(*p) == "alive" {
			p.Status = "removed"
		}
	case "foul":
		if command.Delta != -1 && command.Delta != 1 {
			return ErrInvalidCommand
		}
		p.Fouls = min(4, max(0, p.Fouls+command.Delta))
	case "techFoul", "undoTechFoul":
		if command.NumberValue == nil || (*command.NumberValue != .3 && *command.NumberValue != .6) {
			return ErrInvalidCommand
		}
		value := *command.NumberValue
		if command.Type == "techFoul" {
			if len(p.TechFouls) < 2 {
				p.TechFouls = append(p.TechFouls, value)
				p.Technical = 0
			}
			return nil
		}
		for i := len(p.TechFouls) - 1; i >= 0; i-- {
			if p.TechFouls[i] == value {
				p.TechFouls = slices.Delete(p.TechFouls, i, i+1)
				break
			}
		}
	case "score":
		value := command.NumberValue
		if value == nil || math.IsNaN(*value) || *value < 0 || *value > 1.5 {
			return ErrInvalidCommand
		}
		points := math.Round(*value*100) / 100
		switch command.Field {
		case "bonus":
			p.Bonus = points
		case "penalty":
			p.Penalty = points
		case "technical":
			if len(p.TechFouls) == 0 {
				p.Technical = points
			}
		default:
			return ErrInvalidCommand
		}
	case "bestMove":
		picks, err := s.picks(command.Picks, 3)
		if err != nil {
			return err
		}
		if len(picks) == 0 {
			s.BestMoveOrder = slices.DeleteFunc(s.BestMoveOrder, func(id int) bool { return id == p.Seat })
		} else if !slices.Contains(s.BestMoveOrder, p.Seat) {
			if len(s.BestMoveOrder) == 2 {
				return nil
			}
			s.BestMoveOrder = append(s.BestMoveOrder, p.Seat)
		}
		p.BestMove = picks
	}
	return nil
}

func (s *State) applySpeech(command Command) error {
	if command.ID == nil || len(command.SpeechID) == 0 || len(command.SpeechID) > 64 {
		return ErrInvalidCommand
	}
	p := s.player(*command.ID)
	if command.Type == "speechStarted" {
		if strings.TrimSpace(p.Name) == "" {
			return ErrInvalidCommand
		}
		if s.Speech != nil && s.Speech.ID == command.SpeechID {
			return nil
		}
		if s.status(*p) == "alive" {
			s.currentDay().Morning = false
		}
		s.Speech = &Speech{ID: command.SpeechID, Speaker: p.Seat, Nominees: []int{}}
		return nil
	}
	if s.Speech == nil || s.Speech.ID != command.SpeechID || s.Speech.Speaker != p.Seat || s.Speech.ExtraUsed || p.Fouls >= 2 {
		return ErrInvalidCommand
	}
	p.Fouls += 2
	s.Speech.ExtraUsed = true
	return nil
}

func (s *State) applyNight(command Command) error {
	if command.Index < 0 || command.Index >= len(s.Nights) {
		return ErrInvalidCommand
	}
	night := &s.Nights[command.Index]
	switch command.Field {
	case "shot":
		if command.ID != nil {
			for i := range s.Nights {
				if s.Nights[i].Shot != nil && *s.Nights[i].Shot == *command.ID {
					s.Nights[i].Shot = nil
				}
			}
		}
		night.Shot = command.ID
	case "don":
		night.Don = command.ID
	case "sheriff":
		night.Sheriff = command.ID
	default:
		return ErrInvalidCommand
	}
	trailing := s.Nights[len(s.Nights)-1]
	if trailing.Shot != nil || trailing.Don != nil || trailing.Sheriff != nil {
		s.Nights = append(s.Nights, Night{})
	}
	return nil
}

func (s *State) picks(ids []int, limit int) ([]int, error) {
	if len(ids) > limit {
		return nil, ErrInvalidCommand
	}
	selected := []int{}
	for _, id := range ids {
		if s.player(id) == nil {
			return nil, ErrInvalidCommand
		}
		if !slices.Contains(selected, id) {
			selected = append(selected, id)
		}
	}
	return selected, nil
}

func (s *State) applyReport(command Command) error {
	if command.ID == nil {
		return ErrInvalidCommand
	}
	id := *command.ID
	report := s.report(id)
	var next *Report
	switch command.Type {
	case "addReport":
		if report != nil {
			return nil
		}
		created := newReport(id, true)
		next = &created
	case "deleteReport":
		if night := s.shotNight(id); night >= 0 {
			dismissed := newReport(id, false)
			dismissed.DismissedNight = &night
			next = &dismissed
		}
	case "reportNotes":
		if report == nil || utf8.RuneCountInString(command.Notes) > 2000 {
			return ErrInvalidCommand
		}
		report.Notes = command.Notes
		next = report
	case "reportPicks":
		if report == nil {
			return nil
		}
		limit := seats
		if command.Field == "sheriff" {
			limit = 1
		}
		picks, err := s.picks(command.Picks, limit)
		if err != nil {
			return err
		}
		switch command.Field {
		case "red":
			report.Red = picks
			report.Black = slices.DeleteFunc(report.Black, func(id int) bool { return slices.Contains(picks, id) })
		case "black":
			report.Black = picks
			report.Red = slices.DeleteFunc(report.Red, func(id int) bool { return slices.Contains(picks, id) })
		case "sheriff":
			report.Sheriff = nil
			if len(picks) > 0 {
				report.Sheriff = &picks[0]
			}
		default:
			return ErrInvalidCommand
		}
		next = report
	}
	// Empty automatic reports are derived from the night record.
	if next != nil && next.DismissedNight == nil && !next.Manual && next.Notes == "" &&
		len(next.Red) == 0 && len(next.Black) == 0 && next.Sheriff == nil {
		next = nil
	}
	s.Reports = slices.DeleteFunc(s.Reports, func(r Report) bool { return r.Player == id })
	if next != nil {
		s.Reports = append(s.Reports, *next)
	}
	return nil
}

func (s *State) shuffle(confirmed bool) error {
	occupied := []int{}
	for i, player := range s.Players {
		if strings.TrimSpace(player.Name) != "" {
			occupied = append(occupied, i)
		}
	}
	if len(occupied) < 2 {
		return ErrInvalidCommand
	}
	if s.ActivityStarted && !confirmed {
		return ErrConfirmation
	}
	order := slices.Clone(occupied)
	rand.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	if slices.Equal(order, occupied) {
		order[0], order[1] = order[1], order[0]
	}
	players := slices.Clone(s.Players)
	for i, position := range occupied {
		s.Players[position] = players[order[i]]
	}
	return nil
}
