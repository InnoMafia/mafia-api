package usecase

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
)

type TournamentSettings struct {
	Head, Region, Country, City, Address, Date, Currency, Series, SeriesStage, Social, Stream string
	Days, Capacity                                                                            int
	Cost                                                                                      float64
	Private, Teams, Test, Hidden                                                              bool
	Streams                                                                                   []Stream
}
type Stream struct {
	Day, Table int
	URL        string
}
type Participant struct {
	ID, Team            string
	Confirmed, Paid, DQ bool
}
type Stage struct {
	Name          string
	Rounds, Count int
	Factor        float64
	Swiss, Final  bool
}
type Pair struct {
	A, B string
	Soft bool
}
type Tournament struct {
	Version               int
	Settings              TournamentSettings
	Members               []Participant
	Stages                []Stage
	Judges                map[string]int
	Pairs                 []Pair
	Closed                bool
	FinalRows, FinalTeams []Standing
}
type TournamentInput struct {
	Name *string
	Logo []byte
	Tournament
	Stage   int
	Replace bool
	Seats   map[int][]string
}
type Fixture struct {
	ID                        string
	Round, Table              int
	Players                   []string
	Finished, Locked, Started bool
}
type TournamentView struct {
	Tournament
	Fixtures    []Fixture
	Results     []Standing
	TeamResults []Standing
}
type Schedule struct {
	NewName *string
	NewLogo []byte
	Tournament
	Games            []GameRecord
	Profiles         map[string]Profile
	Accounts         map[string]bool
	Changed, Removed map[string]bool
}
type TournamentStore interface {
	WithTournament(context.Context, string, string, bool, func(*Schedule) error) error
}

func invalid(msg string) error { return fmt.Errorf("%s. %w", msg, ErrEntry) }
func linkOK(s string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	return len(s) <= 1500 && err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}
func (s *Schedule) bootstrap() {
	if s.Version != 0 {
		return
	}
	s.Settings.Days = 1
	s.Settings.Currency = "RUB"
	seen := map[string]bool{}
	for _, g := range s.Games {
		st := g.State
		for _, p := range st.Players {
			if p.ProfileID != "" && !seen[p.ProfileID] {
				s.Members = append(s.Members, Participant{ID: p.ProfileID, Confirmed: true})
				seen[p.ProfileID] = true
			}
		}
		for len(s.Stages) < st.Round {
			s.Stages = append(s.Stages, Stage{Name: fmt.Sprintf("Тур %d", len(s.Stages)+1), Rounds: 1, Count: 10, Factor: 1})
		}
		if st.Round > 0 {
			s.Stages[st.Round-1].Count = max(s.Stages[st.Round-1].Count, 10*st.Table)
		}
	}
}
func (a *Access) Tournament(ctx context.Context, id, action string, version int, in TournamentInput) (TournamentView, error) {
	var view TournamentView
	p := Rights(ctx)
	org := p.CanOrganize(id)
	manager := org || p.Judge[id]
	write := action != "read"
	if write && (p.ID == "" || !manager || ((action == "identity" || action == "settings" || action == "visibility" || action == "reopen") && !org)) {
		return view, ErrGameForbidden
	}
	store, ok := a.db.(TournamentStore)
	if !ok {
		return view, ErrEntry
	}
	err := store.WithTournament(ctx, a.workspace, id, write, func(s *Schedule) error {
		s.bootstrap()
		if write {
			if version != s.Version {
				return ErrRound
			}
			if s.Closed && action != "identity" && action != "reopen" && action != "visibility" {
				return invalid("Турнир завершён")
			}
			if err := s.apply(id, action, in); err != nil {
				return err
			}
			s.Version++
		}
		view.Tournament = s.Tournament
		view.FinalRows = nil
		view.FinalTeams = nil
		visible := manager || !s.Settings.Hidden
		if visible {
			view.Results, view.TeamResults = s.results()
		}
		if !manager {
			view.Pairs = nil
			view.Members = slices.Clone(s.Members)
			for i := range view.Members {
				view.Members[i].Paid = false
			}
		}
		for _, g := range s.Games {
			if s.Removed[g.ID] {
				continue
			}
			st := g.State
			f := Fixture{ID: g.ID, Round: st.Round, Table: st.Table, Started: st.ActivityStarted, Finished: st.Outcome != nil, Locked: manager && locked(g)}
			for _, pl := range st.Players {
				if pl.ProfileID != "" {
					f.Players = append(f.Players, pl.ProfileID)
				}
			}
			view.Fixtures = append(view.Fixtures, f)
		}
		return nil
	})
	return view, err
}
func locked(g GameRecord) bool {
	return g.State.ActivityStarted || g.State.Outcome != nil || g.State.Notes != "" || g.State.Excluded
}
func (s *Schedule) apply(id, action string, in TournamentInput) error {
	if action == "settings" || action == "identity" {
		if in.Name != nil {
			name := strings.TrimSpace(*in.Name)
			if !validText(name, 1, 100) {
				return invalid("Введите название турнира до 100 символов")
			}
			s.NewName = &name
		}
		if len(in.Logo) > 0 {
			image, err := prepareImage(in.Logo)
			if err != nil {
				return invalid("Проверьте логотип")
			}
			s.NewLogo = image
		}
	}
	switch action {
	case "identity":
		return nil
	case "visibility":
		s.Settings.Hidden = in.Settings.Hidden
	case "settings":
		x := in.Settings
		if x.Date != "" {
			if _, err := time.Parse("2006-01-02", x.Date); err != nil {
				return ErrEntry
			}
		}
		if x.Head != "" && !s.Accounts[x.Head] || x.Days < 1 || x.Days > 365 || x.Capacity < 0 || x.Capacity > 500 || x.Cost < 0 || !linkOK(x.Stream) || !linkOK(x.Social) {
			return ErrEntry
		}
		if x.Capacity > 0 && len(s.Members) > x.Capacity {
			return invalid("Состав превышает лимит")
		}
		for _, v := range x.Streams {
			if v.Day < 1 || v.Day > x.Days || v.Table < 1 || v.Table > 50 || v.URL == "" || !linkOK(v.URL) {
				return ErrEntry
			}
		}
		s.Settings = x
	case "members":
		if len(in.Members) > 500 || s.Settings.Capacity > 0 && len(in.Members) > s.Settings.Capacity {
			return invalid("Превышен лимит участников")
		}
		seen := map[string]bool{}
		for _, m := range in.Members {
			if seen[m.ID] || s.Profiles[m.ID].ID == "" || !validText(m.Team, 0, 80) {
				return ErrEntry
			}
			seen[m.ID] = true
		}
		for _, g := range s.Games {
			for _, p := range g.State.Players {
				if p.ProfileID != "" && !seen[p.ProfileID] {
					return invalid("Игрок уже в рассадке. Используйте дисквалификацию или удалите незавершённые игры")
				}
			}
		}
		s.Members = in.Members
	case "stages":
		total := 0
		for i, x := range in.Stages {
			if !validText(strings.TrimSpace(x.Name), 1, 80) || x.Count < 10 || x.Count > 500 || x.Count%10 != 0 || x.Rounds < 1 || x.Rounds > 100 || x.Factor <= 0 || x.Factor > 100 || x.Final && i != len(in.Stages)-1 {
				return invalid("Проверьте этапы. Финал должен быть последним, число игроков кратно десяти")
			}
			total += x.Rounds
		}
		if total > 100 {
			return invalid("Максимум 100 туров")
		}
		for _, g := range s.Games {
			old, _ := stageAt(s.Stages, g.State.Round)
			next, _ := stageAt(in.Stages, g.State.Round)
			if next < 0 || old != next || in.Stages[next].Count != s.Stages[old].Count {
				return invalid("Изменение затронет созданные игры")
			}
		}
		s.Stages = in.Stages
	case "judges":
		used := map[int]bool{}
		for pid, t := range in.Judges {
			if !s.Accounts[pid] || t < 1 || t > 50 || used[t] {
				return invalid("Нужен судья с аккаунтом и свободный стол")
			}
			used[t] = true
		}
		s.Judges = in.Judges
	case "pairs":
		if len(in.Pairs) > 2000 {
			return ErrEntry
		}
		seen := map[encounter]bool{}
		for _, p := range in.Pairs {
			k := pair(p.A, p.B)
			if seen[k] {
				return invalid("Пара уже добавлена")
			}
			seen[k] = true
			if p.A == p.B || s.Profiles[p.A].ID == "" || s.Profiles[p.B].ID == "" {
				return ErrEntry
			}
		}
		s.Pairs = in.Pairs
	case "create", "seat", "import":
		return s.plan(id, action, in)
	case "clear":
		for _, g := range s.Games {
			if g.State.Outcome == nil {
				s.Removed[g.ID] = true
			}
		}
	case "finish":
		if len(s.Games) == 0 {
			return invalid("Нет игр")
		}
		for _, g := range s.Games {
			if g.State.Outcome == nil {
				return invalid("Есть незавершённые игры")
			}
		}
		s.FinalRows, s.FinalTeams = s.results()
		s.Closed = true
	case "reopen":
		s.Closed = false
		s.FinalRows = nil
		s.FinalTeams = nil
	default:
		return ErrEntry
	}
	return nil
}
func stageAt(stages []Stage, r int) (int, int) {
	for i, x := range stages {
		if r <= x.Rounds {
			return i, r
		}
		r -= x.Rounds
	}
	return -1, 0
}
func (s *Schedule) results() ([]Standing, []Standing) {
	if s.Closed {
		return s.FinalRows, s.FinalTeams
	}
	rows := map[string]*Standing{}
	teams := map[string]*Standing{}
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
			if rows[pl.ProfileID] == nil {
				rows[pl.ProfileID] = &Standing{PlayerID: pl.ProfileID}
			}
			v := rows[pl.ProfileID]
			score := st.Score(pl)
			v.Games++
			if score.Victory > 0 {
				v.Wins++
			}
			v.Points += score.Total() * s.Stages[i].Factor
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
		if rows[m.ID] == nil {
			rows[m.ID] = &Standing{PlayerID: m.ID}
		}
		if s.Settings.Teams && m.Team != "" {
			if teams[m.Team] == nil {
				teams[m.Team] = &Standing{PlayerID: m.Team}
			}
			v := teams[m.Team]
			r := rows[m.ID]
			v.Games += r.Games
			v.Wins += r.Wins
			v.Points += r.Points
		}
	}
	rank := func(data map[string]*Standing) []Standing {
		out := []Standing{}
		for _, v := range data {
			v.finish("sum")
			out = append(out, *v)
		}
		slices.SortFunc(out, func(a, b Standing) int {
			if a.Score != b.Score {
				return int(math.Copysign(1, b.Score-a.Score))
			}
			if a.Wins != b.Wins {
				return b.Wins - a.Wins
			}
			return strings.Compare(a.PlayerID, b.PlayerID)
		})
		for i := range out {
			out[i].Rank = i + 1
			if i > 0 && out[i].Score == out[i-1].Score && out[i].Wins == out[i-1].Wins {
				out[i].Rank = out[i-1].Rank
			}
		}
		return out
	}
	return rank(rows), rank(teams)
}
