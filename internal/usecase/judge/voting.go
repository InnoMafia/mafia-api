package judge

import (
	"math"
	"reflect"
	"slices"
)

type Election struct {
	Day        Day    `json:"day"`
	Round      string `json:"round"`
	Electorate []int  `json:"electorate"`
	Votes      []Vote `json:"votes"`
}

func (s *State) election(review *Review) Election {
	day := *s.currentDay()
	if review != nil {
		day = review.Day
	}
	round, entries, electorate := "main", day.Main, day.MainElectorate
	if day.Stage == "runoff" || day.Stage == "lift" {
		round, entries, electorate = "runoff", day.Runoff, day.RunoffElectorate
	}
	if electorate == nil {
		electorate = s.eligible()
	}
	return Election{Day: day, Round: round, Electorate: electorate, Votes: roundVotes(entries, electorate)}
}

func roundVotes(entries []Vote, electorate []int) []Vote {
	if len(entries) == 0 {
		return []Vote{}
	}
	votes := slices.Clone(entries)
	remaining := len(electorate)
	allNamed := true
	assigned := map[int]bool{}
	for i := 0; i < len(votes)-1; i++ {
		vote := &votes[i]
		if vote.Voters != nil {
			vote.Voters = slices.DeleteFunc(slices.Clone(vote.Voters), func(id int) bool { return !slices.Contains(electorate, id) })
			count := len(vote.Voters)
			vote.Count = &count
		}
		// An untouched counter is zero. The last candidate receives the remainder.
		if vote.Count == nil {
			vote.Count = new(int)
		}
		remaining -= *vote.Count
		if *vote.Count != 0 && vote.Voters == nil {
			allNamed = false
		}
		for _, id := range vote.Voters {
			assigned[id] = true
		}
	}
	last := Vote{Candidate: votes[len(votes)-1].Candidate}
	if remaining >= 0 {
		last.Count = &remaining
		if allNamed {
			last.Voters = []int{}
			for _, id := range electorate {
				if !assigned[id] {
					last.Voters = append(last.Voters, id)
				}
			}
		}
	}
	votes[len(votes)-1] = last
	return votes
}

func (s *State) nextOpener(after int) int {
	eligible := s.eligible()
	start := slices.IndexFunc(s.Players, func(p Player) bool { return p.Seat == after })
	for offset := 1; offset <= len(s.Players); offset++ {
		seat := s.Players[(start+offset)%len(s.Players)].Seat
		if slices.Contains(eligible, seat) {
			return seat
		}
	}
	return after
}

func (s *State) storeDay(day Day) {
	if s.Review != nil {
		s.Review.Day = day
		return
	}
	*s.currentDay() = day
}

func (s *State) finishVote(day Day, out []int) {
	day.Out, day.Stage = out, "done"
	if s.Review != nil {
		index := s.Review.Index
		s.Review = nil
		if index < len(s.Days)-1 {
			s.Days[index] = day
			return
		}
	}
	*s.currentDay() = day
	s.Days = append(s.Days, newDay(s.nextOpener(day.Opener), true))
	s.Speech = nil
}

func (s *State) nominationNeedsConfirmation(id int, speechID string) bool {
	day := s.currentDay()
	return s.Speech != nil && s.Speech.ID == speechID &&
		!slices.ContainsFunc(day.Main, func(v Vote) bool { return v.Candidate == id }) &&
		slices.ContainsFunc(day.Main, func(v Vote) bool { return slices.Contains(s.Speech.Nominees, v.Candidate) })
}

func (s *State) applyVote(command Command) error {
	election := s.election(s.Review)
	day := election.Day
	switch command.Type {
	case "nominate":
		if command.ID == nil {
			return ErrInvalidCommand
		}
		if s.Review != nil || day.Stage != "main" {
			return nil
		}
		id := *command.ID
		index := slices.IndexFunc(day.Main, func(v Vote) bool { return v.Candidate == id })
		if index >= 0 {
			wasLast := index == len(day.Main)-1
			day.Main = slices.Delete(day.Main, index, index+1)
			if wasLast && len(day.Main) > 0 {
				day.Main[len(day.Main)-1] = Vote{Candidate: day.Main[len(day.Main)-1].Candidate}
			}
			if s.Speech != nil {
				s.Speech.Nominees = slices.DeleteFunc(s.Speech.Nominees, func(candidate int) bool { return candidate == id })
			}
		} else {
			if !slices.Contains(election.Electorate, id) {
				return nil
			}
			if !command.Confirmed && s.nominationNeedsConfirmation(id, command.SpeechID) {
				return ErrConfirmation
			}
			if len(day.Main) > 0 {
				day.Main[len(day.Main)-1] = Vote{Candidate: day.Main[len(day.Main)-1].Candidate}
			}
			day.Main = append(day.Main, Vote{Candidate: id})
			if s.Speech != nil && s.Speech.ID == command.SpeechID {
				s.Speech.Nominees = append(s.Speech.Nominees, id)
			}
		}
		day.Morning = false
		s.storeDay(day)
	case "voteCount", "voteVoter":
		return s.setVotes(election, command)
	case "endVote":
		s.saveVote(election)
	case "lift":
		if day.Stage != "lift" {
			return nil
		}
		out := []int{}
		if command.Eliminate {
			out = day.Tied
		}
		s.finishVote(day, out)
	case "review":
		if command.Index < 0 || command.Index >= len(s.Days) || (command.Round != "main" && command.Round != "runoff") {
			return ErrInvalidCommand
		}
		if s.Review != nil {
			return nil
		}
		saved := s.Days[command.Index]
		if (command.Round == "main" && len(saved.Main) == 0) || (command.Round == "runoff" && len(saved.Runoff) == 0) {
			return nil
		}
		if saved.Stage != "done" && saved.Stage != "lift" && !(saved.Stage == "runoff" && command.Round == "main") {
			return nil
		}
		saved.Main, saved.Runoff = slices.Clone(saved.Main), slices.Clone(saved.Runoff)
		saved.Stage, saved.Out, saved.Tied = command.Round, []int{}, []int{}
		if command.Round == "main" {
			saved.Runoff, saved.RunoffElectorate = []Vote{}, nil
		}
		s.Review = &Review{Index: command.Index, Day: saved}
	case "cancelReview":
		s.Review = nil
	}
	return nil
}

func (s *State) setVotes(e Election, command Command) error {
	if command.ID == nil {
		return ErrInvalidCommand
	}
	if e.Day.Stage != "main" && e.Day.Stage != "runoff" {
		return nil
	}
	day := e.Day
	entries := &day.Main
	if e.Round == "runoff" {
		entries = &day.Runoff
	}
	if len(*entries) < 2 {
		return nil
	}
	candidates := (*entries)[:len(*entries)-1]
	index := slices.IndexFunc(candidates, func(v Vote) bool { return v.Candidate == *command.ID })
	if index < 0 {
		return nil
	}
	available := len(e.Electorate)
	for i, vote := range e.Votes[:len(candidates)] {
		if i != index {
			available -= *vote.Count
		}
	}
	if command.Type == "voteCount" {
		current := *e.Votes[index].Count
		count := 0
		if command.Delta != 0 {
			if command.NumberValue != nil || (command.Delta != 1 && command.Delta != -1) {
				return ErrInvalidCommand
			}
			count = current + command.Delta
		} else if n := command.NumberValue; n != nil {
			if math.Trunc(*n) != *n || *n < 0 || *n > seats {
				return ErrInvalidCommand
			}
			count = int(*n)
		}
		// Late clicks at the limit are harmless. Allow reducing an old overcount.
		if count < 0 || (count > available && count >= current) {
			return nil
		}
		candidates[index].Count, candidates[index].Voters = &count, nil
	} else {
		if command.Voter != nil && !slices.Contains(e.Electorate, *command.Voter) {
			return nil
		}
		previous := -1
		if command.Voter != nil {
			previous = slices.IndexFunc(candidates, func(v Vote) bool { return slices.Contains(v.Voters, *command.Voter) })
		}
		if command.Voter != nil && previous == -1 && len(e.Votes[index].Voters) >= available {
			return nil
		}
		for i := range candidates {
			if i != index && i != previous {
				continue
			}
			voters := []int{}
			if command.Voter != nil {
				for _, voter := range candidates[i].Voters {
					if voter != *command.Voter {
						voters = append(voters, voter)
					}
				}
				if i == index && previous != index {
					voters = append(voters, *command.Voter)
				}
			}
			count := len(voters)
			candidates[i].Voters, candidates[i].Count = voters, &count
		}
	}
	s.storeDay(day)
	return nil
}

func (s *State) saveVote(e Election) {
	day := e.Day
	if (day.Stage != "main" && day.Stage != "runoff") || len(e.Votes) == 0 {
		return
	}
	leaders, maximum := []int{}, -1
	for _, vote := range e.Votes {
		if vote.Count == nil {
			return
		}
		if *vote.Count > maximum {
			leaders, maximum = leaders[:0], *vote.Count
		}
		if *vote.Count == maximum {
			leaders = append(leaders, vote.Candidate)
		}
	}
	if e.Round == "main" {
		day.Main, day.MainElectorate = e.Votes, e.Electorate
	} else {
		day.Runoff, day.RunoffElectorate = e.Votes, e.Electorate
	}
	if len(leaders) == 1 {
		s.finishVote(day, leaders)
		return
	}
	if e.Round == "runoff" {
		day.Stage, day.Tied = "lift", leaders
		s.storeDay(day)
		return
	}
	if s.Review != nil {
		previous := s.Days[s.Review.Index].Main
		if len(previous) == len(e.Votes) && reflect.DeepEqual(previous[:len(previous)-1], e.Votes[:len(e.Votes)-1]) {
			s.Review = nil
			return
		}
	}
	day.Stage, day.Runoff, day.RunoffElectorate = "runoff", make([]Vote, len(leaders)), nil
	for i, candidate := range leaders {
		day.Runoff[i] = Vote{Candidate: candidate}
	}
	if s.Review != nil {
		day.RunoffElectorate = e.Electorate
	}
	s.storeDay(day)
}
