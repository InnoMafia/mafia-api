package usecase

import (
	"context"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

var (
	ErrAliasCooldown = errors.New("Alias можно менять раз в месяц")
	ErrAlias         = errors.New("Этот адрес уже занят")
	ErrEntry         = errors.New("Проверьте поля и выбранные записи")
	ErrRound         = errors.New("Тур уже опубликован или номер тура изменился. Обновите страницу")
	aliasPattern     = regexp.MustCompile("^[a-z0-9_]{3,24}$")
)

type Club struct {
	AdminOverride                               bool
	ID, Alias, Name, City, Description, OwnerID string
}
type Profile struct {
	AdminOverride                 bool
	ID, Alias, Name, City, ClubID string
	Stats                         Standing
}
type Event struct {
	Tournament                     Tournament `json:"-"`
	ID, ClubID, Name, Kind, Method string
	Minimum, Rounds                int
	Roster                         []string
	Standings                      []Standing
}
type Standing struct {
	PlayerID                     string
	Games, Wins, Rank            int
	Points, Rate, Average, Score float64
}
type Directory struct {
	Clubs   []Club
	Players []Profile
	Events  []Event
}
type DirectoryRepository interface {
	ReadDirectory(context.Context, string) (Directory, error)
	SaveClub(context.Context, string, Club) error
	SavePlayer(context.Context, string, Profile) error
	FindPlayer(context.Context, string, string) (Profile, error)
	CreateEvent(context.Context, string, Event) (string, error)
	PublishRound(context.Context, string, string, int, []string, []judge.State) error
}

func (g *Games) directoryRepo(actor GameActor, workspace string) (DirectoryRepository, error) {
	repo, ok := g.repo.(DirectoryRepository)
	if !actor.canJudge(workspace) || !ok {
		return nil, ErrGameForbidden
	}
	return repo, nil
}

func validText(v string, min, max int) bool {
	n := utf8.RuneCountInString(v)
	return n >= min && n <= max && !strings.ContainsRune(v, 0)
}
func normalize(alias string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(alias), "@"))
}

func (g *Games) SaveClub(ctx context.Context, a GameActor, w string, c Club) (string, error) {
	r, err := g.directoryRepo(a, w)
	if err != nil {
		return "", err
	}
	c.AdminOverride = c.AdminOverride && Rights(ctx).Admin
	c.Alias = normalize(c.Alias)
	c.Name = strings.TrimSpace(c.Name)
	c.City = strings.TrimSpace(c.City)
	c.Description = strings.TrimSpace(c.Description)
	if !aliasPattern.MatchString(c.Alias) || !validText(c.Name, 1, 80) || !validText(c.City, 0, 80) || !validText(c.Description, 0, 1000) {
		return "", ErrEntry
	}
	return c.Alias, r.SaveClub(ctx, w, c)
}

func (g *Games) SavePlayer(ctx context.Context, a GameActor, w string, p Profile) (string, error) {
	r, err := g.directoryRepo(a, w)
	if err != nil {
		return "", err
	}
	p.AdminOverride = p.AdminOverride && Rights(ctx).Admin
	p.Alias = normalize(p.Alias)
	p.Name = strings.TrimSpace(p.Name)
	p.City = strings.TrimSpace(p.City)
	if !aliasPattern.MatchString(p.Alias) || !validText(p.Name, 1, 40) || !validText(p.City, 0, 80) {
		return "", ErrEntry
	}
	return p.Alias, r.SavePlayer(ctx, w, p)
}

func (g *Games) CreateEvent(ctx context.Context, a GameActor, w string, e Event) (string, error) {
	r, err := g.directoryRepo(a, w)
	if err != nil {
		return "", err
	}
	e.Name = strings.TrimSpace(e.Name)
	if !validText(e.Name, 1, 100) || e.ClubID == "" || e.Minimum < 0 || !slices.Contains([]string{"ratings", "tournaments"}, e.Kind) || !slices.Contains([]string{"sum", "average", "weighted"}, e.Method) {
		return "", ErrEntry
	}
	if e.Kind == "tournaments" {
		e.Method = "sum"
		e.Minimum = 0
	}
	return r.CreateEvent(ctx, w, e)
}

func (g *Games) PublishRound(ctx context.Context, a GameActor, w, id string, round int, ids []string) error {
	r, err := g.directoryRepo(a, w)
	if err != nil {
		return err
	}
	if round < 1 || len(ids) < 10 || len(ids)%10 != 0 || len(ids) > 500 {
		return ErrEntry
	}
	d, err := r.ReadDirectory(ctx, w)
	if err != nil {
		return err
	}
	profiles := map[string]Profile{}
	for _, p := range d.Players {
		profiles[p.ID] = p
	}
	tables := make([]judge.State, len(ids)/10)
	for i, pid := range ids {
		p, ok := profiles[pid]
		if !ok {
			return ErrEntry
		}
		delete(profiles, pid)
		t := i / 10
		if i%10 == 0 {
			tables[t] = judge.NewState()
			tables[t].Round = round
			tables[t].Table = t + 1
			tables[t].EventID = id
		}
		seat := &tables[t].Players[i%10]
		seat.ProfileID, seat.Name, seat.Alias = p.ID, p.Name, p.Alias
	}
	return r.PublishRound(ctx, w, id, round, ids, tables)
}

func (g *Games) Directory(ctx context.Context, a GameActor, w string) (Directory, error) {
	r, err := g.directoryRepo(a, w)
	if err != nil {
		return Directory{}, err
	}
	d, err := r.ReadDirectory(ctx, w)
	if err != nil {
		return Directory{}, err
	}
	games, err := g.List(ctx, a, w)
	if err != nil {
		return Directory{}, err
	}
	d.calculate(games)
	byEvent := map[string][]GameRecord{}
	for _, g := range games {
		if g.State.Round > 0 {
			byEvent[g.State.EventID] = append(byEvent[g.State.EventID], g)
		}
	}
	for i := range d.Events {
		e := &d.Events[i]
		if e.Kind != "tournaments" || e.Tournament.Version == 0 {
			continue
		}
		if e.Tournament.Settings.Hidden {
			e.Standings = nil
			continue
		}
		schedule := Schedule{Tournament: e.Tournament, Games: byEvent[e.ID]}
		e.Standings, _ = schedule.results()
	}
	return d, nil
}

func (s *Standing) add(pid string, score judge.Score) {
	s.PlayerID = pid
	s.Games++
	if score.Victory > 0 {
		s.Wins++
	}
	s.Points += score.Total()
}
func (s *Standing) finish(method string) {
	if s.Games == 0 {
		return
	}
	s.Points = math.Round(s.Points*1000) / 1000
	s.Rate = math.Round(float64(s.Wins)*10000/float64(s.Games)) / 10000
	s.Average = math.Round(s.Points*10000/float64(s.Games)) / 10000
	s.Score = s.Points
	switch method {
	case "weighted":
		s.Score = math.Round(math.Round(s.Points*1000)*math.Round(s.Rate*10000)/100000) / 100
	case "average":
		s.Score = s.Average
	}
}
func (d *Directory) calculate(games []GameRecord) {
	all := map[string]*Standing{}
	for i, p := range d.Players {
		all[p.ID] = &d.Players[i].Stats
	}
	byEvent := map[string]map[string]*Standing{}
	for _, g := range games {
		if g.State.Outcome == nil || g.State.Excluded {
			continue
		}
		key := g.State.EventID
		if byEvent[key] == nil {
			byEvent[key] = map[string]*Standing{}
		}
		for _, p := range g.State.Players {
			if all[p.ProfileID] == nil {
				continue
			}
			score := g.State.Score(p)
			all[p.ProfileID].add(p.ProfileID, score)
			if byEvent[key][p.ProfileID] == nil {
				byEvent[key][p.ProfileID] = &Standing{}
			}
			byEvent[key][p.ProfileID].add(p.ProfileID, score)
		}
	}
	for _, s := range all {
		s.finish("sum")
	}
	for i := range d.Events {
		e := &d.Events[i]
		for _, s := range byEvent[e.ID] {
			if s.Games < e.Minimum {
				continue
			}
			s.finish(e.Method)
			e.Standings = append(e.Standings, *s)
		}
		slices.SortFunc(e.Standings, func(x, y Standing) int {
			if x.Score > y.Score {
				return -1
			}
			if x.Score < y.Score {
				return 1
			}
			return strings.Compare(x.PlayerID, y.PlayerID)
		})
		for j := range e.Standings {
			rank := j + 1
			if j > 0 && e.Standings[j].Score == e.Standings[j-1].Score {
				rank = e.Standings[j-1].Rank
			}
			e.Standings[j].Rank = rank
		}
	}
}
