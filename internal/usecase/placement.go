package usecase

import (
	"fmt"
	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
	"math/rand/v2"
	"slices"
)

type encounter [2]string

func pair(a, b string) encounter {
	if a > b {
		a, b = b, a
	}
	return encounter{a, b}
}

func (s *Schedule) plan(id, action string, in TournamentInput) error {
	if in.Stage < 0 || in.Stage >= len(s.Stages) {
		return ErrEntry
	}
	x := s.Stages[in.Stage]
	start := 1
	for _, stage := range s.Stages[:in.Stage] {
		start += stage.Rounds
	}
	index := map[[2]int]int{}
	for i, g := range s.Games {
		index[[2]int{g.State.Round, g.State.Table}] = i
	}
	if action == "create" {
		for r := start; r < start+x.Rounds; r++ {
			for t := 1; t <= x.Count/10; t++ {
				if _, ok := index[[2]int{r, t}]; ok {
					continue
				}
				st := judge.NewState()
				st.EventID = id
				st.Round = r
				st.Table = t
				s.Games = append(s.Games, GameRecord{State: st})
			}
		}
		return nil
	}
	if (action == "import") != (len(in.Seats) > 0) || x.Swiss && len(in.Seats) > 1 {
		return ErrEntry
	}
	for r, seats := range in.Seats {
		if len(seats) != x.Count {
			return invalid("Нужен полный тур")
		}
		if r < start || r >= start+x.Rounds {
			return invalid("Тур вне выбранной стадии")
		}
	}
	eligible := map[string]bool{}
	ids := []string{}
	for _, m := range s.Members {
		if m.Confirmed && !m.DQ {
			eligible[m.ID] = true
			ids = append(ids, m.ID)
		}
	}
	if len(ids) < x.Count {
		return invalid("Недостаточно подтверждённых игроков")
	}
	if start > 1 {
		for r := 1; r < start; r++ {
			i, _ := stageAt(s.Stages, r)
			for t := 1; t <= s.Stages[i].Count/10; t++ {
				j, ok := index[[2]int{r, t}]
				if !ok || s.Games[j].State.Outcome == nil {
					return invalid("Сначала завершите предыдущую стадию")
				}
			}
		}
	}
	previous := *s
	previous.Games = nil
	for _, g := range s.Games {
		if g.State.Round < start {
			previous.Games = append(previous.Games, g)
		}
	}
	rank, _ := previous.results()
	if start > 1 || x.Swiss {
		ids = nil
		for _, v := range rank {
			if eligible[v.PlayerID] {
				ids = append(ids, v.PlayerID)
			}
		}
	}
	if start > 1 || action != "import" {
		ids = ids[:x.Count]
	}
	if x.Swiss {
		current, _ := s.results()
		qualified := map[string]bool{}
		for _, pid := range ids {
			qualified[pid] = true
		}
		ids = nil
		for _, v := range current {
			if qualified[v.PlayerID] {
				ids = append(ids, v.PlayerID)
			}
		}
	}
	order := map[string]int{}
	for i, pid := range ids {
		order[pid] = i
	}
	costs := map[encounter]int{}
	for _, p := range s.Pairs {
		v := 10000
		if !p.Soft {
			v = -1
		}
		costs[pair(p.A, p.B)] = v
	}
	judges := map[int]string{}
	for pid, t := range s.Judges {
		judges[t] = pid
	}
	positions := map[string][10]int{}
	record := func(st judge.State) {
		for i, p := range st.Players {
			a := p.ProfileID
			if a == "" {
				continue
			}
			v := positions[a]
			v[i]++
			positions[a] = v
			for _, other := range st.Players[:i] {
				k := pair(a, other.ProfileID)
				if costs[k] >= 0 {
					costs[k]++
				}
			}
		}
	}
	for _, g := range s.Games {
		if g.State.Round < start {
			record(g.State)
		}
	}
	changed := false
	for r := start; r < start+x.Rounds; r++ {
		fixed := map[int][]string{}
		done := true
		for t := 1; t <= x.Count/10; t++ {
			j, ok := index[[2]int{r, t}]
			if !ok {
				return invalid("Сначала создайте игры стадии")
			}
			g := s.Games[j]
			if g.State.Outcome == nil {
				done = false
			}
			if locked(g) || (!in.Replace && g.State.Players[0].ProfileID != "") || action == "import" && in.Seats[r] == nil {
				fixed[t] = []string{}
				for _, p := range g.State.Players {
					fixed[t] = append(fixed[t], p.ProfileID)
				}
				record(g.State)
			}
		}
		if len(fixed) == x.Count/10 {
			if action == "import" && in.Seats[r] != nil {
				return invalid("Тур уже заполнен или начат")
			}
			if x.Swiss && !done {
				return invalid("Сначала завершите предыдущий тур")
			}
			continue
		}
		pool := slices.Clone(ids)
		for _, table := range fixed {
			for _, pid := range table {
				if i := slices.Index(pool, pid); i >= 0 {
					pool = slices.Delete(pool, i, i+1)
				}
			}
		}
		if x.Swiss && r > start && len(fixed) > 0 {
			return invalid("Завершите предыдущий тур")
		}
		supplied := in.Seats[r]
		if action == "import" && len(supplied) != x.Count {
			return invalid("В CSV нужен полный тур")
		}
		// Search several randomized greedy layouts. Swiss uses ranking order as a proximity cost.
		bestScore := int(^uint(0) >> 1)
		var best []string
		attempts := max(4, 600/x.Count)
		if len(supplied) > 0 {
			attempts = 1
		}
		for try := 0; try < attempts; try++ {
			left := slices.Clone(pool)
			if !x.Swiss || try > 0 {
				rand.Shuffle(len(left), func(i, j int) { left[i], left[j] = left[j], left[i] })
			}
			layout := make([]string, x.Count)
			total := 0
			valid := true
			for pos := range layout {
				t := pos/10 + 1
				if fixed[t] != nil {
					if len(supplied) > 0 && supplied[pos] != fixed[t][pos%10] {
						valid = false
						break
					}
					continue
				}
				choice, low := -1, 1<<30
				for k, pid := range left {
					if len(supplied) > 0 && pid != supplied[pos] {
						continue
					}
					score := positions[pid][pos%10] * 20
					if x.Swiss {
						delta := order[pid]/10 - (t - 1)
						score += delta * delta * 500
					}
					ref := judges[t]
					if ref != "" {
						v := costs[pair(pid, ref)]
						if pid == ref || v < 0 {
							continue
						}
						score += v
					}
					for _, q := range layout[pos-pos%10 : pos] {
						v := costs[pair(q, pid)]
						if v < 0 {
							score = -1
							break
						}
						score += v * 4
					}
					if score >= 0 && score < low {
						choice = k
						low = score
					}
				}
				if choice < 0 {
					valid = false
					break
				}
				total += low
				layout[pos] = left[choice]
				left = slices.Delete(left, choice, choice+1)
			}
			if valid && total < bestScore {
				bestScore = total
				best = layout
			}
		}
		if best == nil {
			return invalid(fmt.Sprintf("Тур %d: проверьте состав, ограничения и судей", r))
		}
		for pos, pid := range best {
			if pid == "" {
				continue
			}
			g := &s.Games[index[[2]int{r, pos/10 + 1}]]
			p := s.Profiles[pid]
			seat := &g.State.Players[pos%10]
			seat.Name = p.Name
			seat.Alias = p.Alias
			seat.ProfileID = pid
			s.Changed[g.ID] = true
			changed = true
			if pos%10 == 9 {
				record(g.State)
			}
		}
		if x.Swiss {
			break
		}
	}
	if !changed {
		return invalid("Нет доступных игр. Проверьте завершение тура и флаг перезаписи")
	}
	return nil
}
